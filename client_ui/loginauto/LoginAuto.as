// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The login without a form (Start-Client's launcher mode).
//
// The player logs in on Start-Client's launcher page before the game starts; this class covers the game's login screen
// and presses its LOGIN once, and Start-Client's front puts the launcher's login into the request the game sends. In
// launcher mode Start-Client's setup places this class on the login movie's root timeline with four added tags,
// instead of the server picker's (the game's own bytecode stays as it is), and writes a status file into the same
// added archive, UI/Scaleform/LoginScreen/dglogin.json (a line format, read below), before the game starts.
//
// The cover is drawn in the constructor, so it is in the movie's first rendered frame, before the status file (read
// asynchronously) says whether it stays: the form is never drawn without it. A status file that doesn't say "on" (the
// setup's default), or none, takes it away again (then the class shows nothing and does nothing).
// What it does with a status file that says "on":
//   - the cover over the whole stage, above the movie's own content: "Connecting to <server>", then "Logging in as
//     <name>"; it takes the mouse (the cover is the topmost thing hit) and the keys (a capture listener on the stage
//     stops every key before the form sees it), so nothing reaches the form;
//   - every frame it asks the movie's root GetCurrentState() (public; 2 = the login state, 3 = processing, 4 = the
//     error state) and at the first 2 calls the root's own OnLoginClicked() once: the game's own path, with the form's
//     fields as they are (Start-Client's front swaps the launcher's login in). Every later entry into the login
//     state from another one (the game back at its login screen after a kick, or after the player's Retry in the
//     game's own "Network connection was lost" dialog, also from the error state or after "didn't start") is a new
//     login screen: pressed once more, at most MAX_PRESSES times (Start-Client's front caps the re-logins itself);
//   - at 4 it says "The login failed: see the launcher" (Start-Client has the code and closes the game).
// It sets no property of the game's objects, reads none of their members, adds no listener to the game's controls,
// and calls nothing of the movie's but those two public functions of its root.
//
// Its notes in the game's log (LAUNCH4b; TESTS ONLY: only with the status file's line "notes 1", which only
// Start-Client's test hook --test-login-notes writes, so a player's cover makes no load that can fail and logs
// nothing): AS3's trace() reaches no log in this client, but a file the
// archives lack makes the game's file depot log an assert with its path ("load failed ...", FileDepot.cpp 138, the
// game goes on). So each note is a load of a file that doesn't exist, named for what it says:
// LoginScreen/dgn<k>-<what>.json, <k> counting up (each message is logged once), <what> lower case: "c<ms>f<n>" the
// cover built at <ms> after the player's start with <n> frames of this movie entered before it (0: built before the
// movie's first frame), "f1s<0|1>" the movie's first frame (on the stage or not), "on<ms>f<n>" the status file's
// "on", "st<state>f<n>" each state the root reports, "press<k>f<n>", "err"/"nologin" when it says so, "hb<ms>f<n>" a
// heartbeat each second for the first 30, "gone<ms>f<n>" when the movie takes it off the stage. At most MAX_NOTES.
// They come out in Application.log beside the game's states.
//
// Build: re/scripts/build_picker.py loginauto (the Apache Flex SDK's mxmlc).

package {
    import flash.display.MovieClip;
    import flash.display.Sprite;
    import flash.events.Event;
    import flash.events.IOErrorEvent;
    import flash.events.KeyboardEvent;
    import flash.net.URLLoader;
    import flash.net.URLRequest;
    import flash.text.TextField;
    import flash.text.TextFormat;
    import flash.text.TextFormatAlign;
    import flash.utils.getTimer;

    public class LoginAuto extends MovieClip {
        // the status file (the movie's file opener keeps the .json extension; moviepatch.LoginStatusPath)
        private static const STATUS_URL:String = "LoginScreen/dglogin.json";
        private static const STATUS_MAGIC:String = "dawngate-login";
        // the login screen's states (maxis.LoginScreen's kStateLogin, kStateError)
        private static const STATE_LOGIN:int = 2;
        private static const STATE_ERROR:int = 4;
        // presses of one movie instance at most (the first login and re-logins after the game came back)
        private static const MAX_PRESSES:int = 4;
        // a minute without the login state: the cover says so (it stays; the launcher can close the game)
        private static const WAIT_MS:int = 60000;
        // still the login state this long after the press: the press didn't start a login (it is never repeated)
        private static const PRESS_MS:int = 10000;

        private static const TEXT_CONNECTING:String = "Connecting to {1}";
        private static const TEXT_LOGGING_IN:String = "Logging in as {1}";
        private static const TEXT_FAILED:String = "The login failed: see the launcher";
        private static const TEXT_NO_LOGIN:String = "The login didn't start: see the launcher";

        private var active:Boolean = false;
        private var pressed:Boolean = false;
        private var presses:int = 0;
        private var lastState:int = -1;
        private var failed:Boolean = false;
        private var startedAt:int = 0;
        private var pressedAt:int = 0;
        private var server:String = "";
        private var login:String = "";
        private var cover:Sprite;
        private var line1:TextField;
        private var line2:TextField;
        private var keysTaken:Boolean = false;
        // the notes (see above): the facts of the construction, kept until the status file says "on"
        private static const NOTE_PREFIX:String = "LoginScreen/dgn";
        private static const MAX_NOTES:int = 60;
        private var notes:int = 0;
        private var notesOn:Boolean = false;
        private var frames:int = 0;
        private var builtAt:int = 0;
        private var builtFrames:int = -1;
        private var firstOnStage:int = -1;
        private var heartbeats:int = 0;

        public function LoginAuto() {
            super();
            builtAt = getTimer();
            builtFrames = frames;
            addEventListener(Event.ENTER_FRAME, countFrame);
            // the cover at once: the status file arrives a frame or more later, the form must not show before it
            cover = new Sprite();
            cover.graphics.beginFill(0x0B0D12, 1);
            cover.graphics.drawRect(-4000, -4000, 12000, 12000);
            cover.graphics.endFill();
            addChild(cover);
            mouseEnabled = true;
            mouseChildren = false;
            visible = true;
            var l:URLLoader = new URLLoader();
            l.addEventListener(Event.COMPLETE, function (e:Event):void {
                parse(String(l.data));
            });
            l.addEventListener(IOErrorEvent.IO_ERROR, function (e:Event):void {
                idle();
            });
            try {
                l.load(new URLRequest(STATUS_URL));
            } catch (err:Error) {
                idle();
            }
        }

        // the movie's frames since the construction (the notes' frame numbers)
        private function countFrame(e:Event):void {
            frames++;
            if (frames == 1) {
                firstOnStage = stage != null ? 1 : 0;
            }
        }

        // a note in the game's log: the load of a file that doesn't exist (the file depot logs its path); only active
        private function note(what:String):void {
            if (!active || !notesOn || notes >= MAX_NOTES) {
                return;
            }
            notes++;
            var l:URLLoader = new URLLoader();
            l.addEventListener(IOErrorEvent.IO_ERROR, function (e:Event):void {
            });
            l.addEventListener(Event.COMPLETE, function (e:Event):void {
            });
            try {
                l.load(new URLRequest(NOTE_PREFIX + notes + "-" + what + ".json"));
            } catch (err:Error) {
            }
        }

        private function onRemoved(e:Event):void {
            note("gone" + getTimer() + "f" + frames);
        }

        // no launcher login: the cover goes, the class does nothing more
        private function idle():void {
            if (active) {
                return;
            }
            removeEventListener(Event.ENTER_FRAME, countFrame);
            visible = false;
            mouseEnabled = false;
            if (cover != null && cover.parent == this) {
                removeChild(cover);
            }
            cover = null;
        }

        // -- the status file --------------------------------------------------------------------------------------
        // Lines of tab-separated fields (UTF-8), padded with line ends to a fixed size:
        //   dawngate-login  1
        //   on              1          launcher mode: cover the form and press LOGIN (the setup's default lacks it)
        //   server          <name>     the server's display name
        //   name            <login>    the login name
        //   end
        private function parse(text:String):void {
            var lines:Array = text.split("\r").join("").split("\n");
            if (lines.length < 2 || String(lines[0]).split("\t")[0] != STATUS_MAGIC) {
                idle();
                return;
            }
            var on:Boolean = false;
            var ended:Boolean = false;
            for (var i:int = 1; i < lines.length; i++) {
                var f:Array = String(lines[i]).split("\t");
                switch (String(f[0])) {
                    case "on":
                        on = f.length > 1 && f[1] == "1";
                        break;
                    case "server":
                        server = f.length > 1 ? String(f[1]) : "";
                        break;
                    case "name":
                        login = f.length > 1 ? String(f[1]) : "";
                        break;
                    case "notes":
                        notesOn = f.length > 1 && f[1] == "1";
                        break;
                    case "end":
                        ended = true;
                        break;
                }
                if (ended) {
                    break;
                }
            }
            if (on && ended) {
                start();
            } else {
                idle();
            }
        }

        // -- the cover --------------------------------------------------------------------------------------------

        private function start():void {
            active = true;
            startedAt = getTimer();
            line1 = text(26, 0xD9B45A);
            line2 = text(15, 0xB8B2A6);
            addChild(line1);
            addChild(line2);
            say(fill(TEXT_CONNECTING, server != "" ? server : "the server"), "");
            mouseEnabled = true;
            mouseChildren = false;
            visible = true;
            addEventListener(Event.ENTER_FRAME, onFrame);
            addEventListener(Event.REMOVED_FROM_STAGE, onRemoved);
            note("c" + builtAt + "f" + builtFrames);
            if (firstOnStage >= 0) {
                note("f1s" + firstOnStage);
            }
            note("on" + startedAt + "f" + frames);
            onFrame(null);
        }

        private function text(size:int, color:uint):TextField {
            var t:TextField = new TextField();
            t.embedFonts = true;
            t.selectable = false;
            t.mouseEnabled = false;
            var fmt:TextFormat = new TextFormat("$Body", size, color);
            fmt.align = TextFormatAlign.CENTER;
            t.defaultTextFormat = fmt;
            t.height = size + 12;
            return t;
        }

        private static function fill(s:String, a:String):String {
            return s.split("{1}").join(a);
        }

        private function say(a:String, b:String):void {
            line1.text = a;
            line2.text = b;
            layout();
        }

        private function layout():void {
            var w:Number = 1280;
            var h:Number = 720;
            if (stage != null && stage.stageWidth > 0 && stage.stageHeight > 0) {
                w = stage.stageWidth;
                h = stage.stageHeight;
            }
            line1.width = w;
            line2.width = w;
            line1.x = 0;
            line2.x = 0;
            line1.y = Math.round(h / 2 - line1.height);
            line2.y = Math.round(h / 2 + 4);
        }

        // the keys: every key stops at the stage before the form (or anything of the movie) sees it
        private function onKey(e:KeyboardEvent):void {
            e.stopImmediatePropagation();
        }

        private function takeKeys():void {
            if (keysTaken || stage == null) {
                return;
            }
            keysTaken = true;
            stage.addEventListener(KeyboardEvent.KEY_DOWN, onKey, true, 1000);
            stage.addEventListener(KeyboardEvent.KEY_UP, onKey, true, 1000);
        }

        private function takeFocus():void {
            try {
                if (stage != null && stage.focus != this) {
                    stage.focus = this;
                }
            } catch (err:Error) {
            }
        }

        // the movie's state, from its root's public GetCurrentState() (-1: none)
        private function state():int {
            try {
                var r:Object = root;
                if (r != null && r["GetCurrentState"] is Function) {
                    return int(r["GetCurrentState"]());
                }
            } catch (err:Error) {
            }
            return -1;
        }

        private function onFrame(e:Event):void {
            if (!active) {
                return;
            }
            takeKeys();
            takeFocus();
            var st:int = state();
            if (st != lastState) {
                note("st" + (st < 0 ? "x" : String(st)) + "f" + frames);
            }
            if (heartbeats < 30 && getTimer() - startedAt >= heartbeats * 1000) {
                heartbeats++;
                note("hb" + getTimer() + "f" + frames);
            }
            var entered:Boolean = st == STATE_LOGIN && lastState != STATE_LOGIN;
            lastState = st;
            if (entered && (pressed || failed) && presses < MAX_PRESSES) {
                pressed = false; // the login state entered again: a new login screen
                failed = false;
            }
            if (!pressed && st == STATE_LOGIN && !failed) {
                pressed = true;
                presses++;
                pressedAt = getTimer();
                note("press" + presses + "f" + frames);
                say(fill(TEXT_LOGGING_IN, login), server);
                try {
                    root["OnLoginClicked"]();
                } catch (err:Error) {
                }
                return;
            }
            if (st == STATE_ERROR && !failed) {
                failed = true;
                note("err" + "f" + frames);
                say(TEXT_FAILED, "");
                return;
            }
            if (pressed && !failed && st == STATE_LOGIN && getTimer() - pressedAt > PRESS_MS) {
                failed = true;
                note("nologin" + "f" + frames);
                say(TEXT_NO_LOGIN, "");
                return;
            }
            if (!pressed && !failed && getTimer() - startedAt > WAIT_MS) {
                failed = true;
                note("nologin" + "f" + frames);
                say(TEXT_NO_LOGIN, "");
            }
        }
    }
}
