// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The player's own item sets, kept in the front end's code movie (UIRuntime.gfx), which lives as long as the client and
// also runs the match: the Loadouts screen's editor (client_ui/loadouts/ItemSetEditor.as) changes them, the match's shop
// (client_ui/itemshop/ShopSets.as) reads them. Both find this class by getDefinitionByName("ItemSets").
//
// For the shop (fixed; it changes nothing in what it gets):
//   ItemSets.known            the sets of this login are complete
//   ItemSets.state(shaper)    the server's last itemsets.state of that shaper ("PC_ShadowAssassin"): {shaper, marked,
//                             sets: [{slot, name, groups: [{name, items}]}]}, or null without a saved set. Never a draft.
//
// For the editor, which asks each frame and leaves nothing of its own behind here (its movie is unloaded when the screen
// closes, so no function, event listener or object of it may stay; notes are copied):
//   ItemSets.version          counts up whenever something it can show changed
//   ItemSets.ask(call, args)  sends a change to the server, returns a number; answer(number) is null until the server's
//                             answer: {ok, reason}, the reason a code of the server's, "lost" without an answer, "match"
//                             when a match began to load first
//   ItemSets.recommended(shaper)  the game's recommended headings, null until the server sent them (asks by itself)
//   ItemSets.keep(name, value), kept(name)  the editor's notes (its unsaved set) for the time of the login
//   ItemSets.wake()           the screen opened: one more try at a server that didn't answer
//
// The connection (opendawngate.ServerChannel) is open only while something is asked: after the login, for the editor's
// calls, and for a second look after a connection that broke. It is never open from the match's loading screen to the
// match's end: whatever is under way then is dropped at once and read again in the menu. An older server knows none of
// the calls and never answers: after TRIES the sets stay unknown and the editor adds no tab.
//
// The calls and answers: docs/development/ui-channel.md, "Item sets". At most one itemsets.get in GET_MS.
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.Loader;
    import flash.display.MovieClip;
    import flash.display.Stage;
    import flash.events.Event;
    import flash.external.ExternalInterface;
    import flash.utils.getDefinitionByName;
    import flash.utils.getQualifiedClassName;
    import flash.utils.getQualifiedSuperclassName;
    import flash.utils.getTimer;

    import opendawngate.ServerChannel;

    public class ItemSets extends MovieClip {
        private static const INJECTOR:String = "com.gravity.framework.core.inject.GInjector";
        private static const STAGE_CONTROLLER:String = "com.gravity.framework.core.IStageController";
        private static const START_MS:int = 5000;   // no look at the framework before then
        private static const STEP_MS:int = 250;     // between looks while no connection is open
        private static const LOOK_MS:int = 1000;    // between questions to the game: who is logged in, is a match on
        private static const GONE_MS:int = 3000;    // without a player's name this long: logged out
        private static const BACK_MS:int = 3000;    // after a match, before the first connection
        private static const GET_MS:int = 1100;     // between two itemsets.get (the server's texts come in up to three)
        private static const WAIT_MS:int = 10000;   // for the connection and for each answer
        private static const TRIES:int = 3;
        private static const RETRY_MS:int = 30000;
        private static const WALK_DEPTH:int = 4;
        private static const MAX_SAID:int = 12;

        public static var me:ItemSets = null;
        public static var debug:Boolean = false;    // the editor sets it from the item list's "debug 1": lines in the log
        private static var said:int = 0;

        private var born:int;
        private var lastStep:int = 0;
        private var lastLook:int = 0;
        private var stageRef:Stage = null;
        private var container:DisplayObjectContainer = null;
        private var playing:Boolean = false;        // the game's own word at the last look: in a match or at its end
        private var match:Boolean = false;          // from the loading screen to the match's end
        private var matchSeen:Boolean = false;      // (debug) the match itself was seen
        private var backAt:int = 0;

        private var user:String = "";
        private var goneSince:int = -1;
        private var sets:Object = {};               // shaper -> its state
        private var complete:Boolean = false;
        private var stale:Boolean = false;          // a call was cut off: the server may have more than `sets`
        private var recs:Object = {};               // shaper -> the recommended headings
        private var recsAt:Object = {};             // shaper -> when they were last asked for in vain
        private var notes:Object = {};
        private var count:int = 0;                  // version

        private var chan:ServerChannel = null;
        private var isUp:Boolean = false;           // the channel is open or opening
        private var movedAt:int = 0;                // when the connection last did something
        private var jobs:Array = [];                // [{id, call, args}] still to send
        private var busy:Object = null;             // the one sent
        private var answers:Object = {};
        private var lastId:int = 0;
        private var fresh:Object = null;            // the states of the answers to itemsets.get so far
        private var from:String = "";
        private var getting:Boolean = false;        // an itemsets.get is sent
        private var getAt:int = -100000;
        private var tries:int = 0;
        private var tryAt:int = 0;

        public function ItemSets() {
            super();
            mouseEnabled = false;
            mouseChildren = false;
            born = getTimer();
            me = this;
            addEventListener(Event.ENTER_FRAME, onFrame, false, 0, false);
        }

        // ---- for the shop ----

        public static function get known():Boolean {
            return me != null && me.complete;
        }

        public static function state(shaper:String):Object {
            return me != null && me.sets.hasOwnProperty(shaper) ? me.sets[shaper] : null;
        }

        // ---- for the editor ----

        public static function get version():int {
            return me != null ? me.count : 0;
        }

        public static function ask(call:String, args:Object):int {
            if (me == null) {
                return 0;
            }
            var id:int = ++me.lastId;
            me.jobs.push({id: id, call: call, args: copy(args)});
            return id;
        }

        public static function answer(id:int):Object {
            if (me == null || id == 0) {
                return {ok: false, reason: "lost"};
            }
            var a:Object = me.answers[id];
            if (a == null) {
                return null;
            }
            delete me.answers[id];
            return a;
        }

        public static function recommended(shaper:String):Object {
            if (me == null) {
                return null;
            }
            if (me.recs.hasOwnProperty(shaper)) {
                return me.recs[shaper];
            }
            if (!me.asked(shaper) && (me.recsAt[shaper] == undefined || getTimer() - me.recsAt[shaper] > WAIT_MS)) {
                me.recsAt[shaper] = getTimer();
                me.jobs.push({id: 0, call: "itemsets.recommended", args: {shaper: shaper}});
            }
            return null;
        }

        public static function keep(name:String, value:Object):void {
            if (me != null) {
                me.notes[name] = copy(value);
            }
        }

        public static function kept(name:String):Object {
            return me != null && me.notes.hasOwnProperty(name) ? copy(me.notes[name]) : null;
        }

        public static function wake():void {
            if (me != null && (!me.complete || me.stale) && me.tries >= TRIES && getTimer() >= me.tryAt) {
                me.tries = TRIES - 1;
            }
        }

        // plain objects, arrays and simple values, all new
        public static function copy(v:Object):Object {
            var out:Object;
            if (v is Array) {
                out = [];
                for (var i:int = 0; i < v.length; i++) {
                    out.push(copy(v[i]));
                }
                return out;
            }
            if (v == null || v is String || v is Number || v is Boolean) {
                return v;
            }
            out = {};
            for (var k:String in v) {
                out[k] = copy(v[k]);
            }
            return out;
        }

        // ---- the loop ----

        private static function say(s:String):void {
            if (!debug || said >= MAX_SAID) {
                return;
            }
            said++;
            try {
                ExternalInterface.call("Assert", "ItemSets: " + s);
            } catch (e:Error) {
            }
        }

        private function onFrame(e:Event):void {
            var now:int = getTimer();
            if (now - born < START_MS || (!isUp && now - lastStep < STEP_MS)) {
                return;
            }
            lastStep = now;
            try {
                step(now);
            } catch (err:Error) {
                say("frame: " + err.message);
                drop();
                tries = TRIES;
                tryAt = now + RETRY_MS;
            }
        }

        private function step(now:int):void {
            if (!findContainer()) {
                return;
            }
            var look:Boolean = now - lastLook >= LOOK_MS;
            if (look) {
                lastLook = now;
                playing = ExternalInterface.call("Global.IsLocalUserPlayingGame") == true;
            }
            if (playing || holds("gameplay", "LoadingScreen") || holds("hud", "ShaperPanel")) {
                if (!match) {
                    match = true;
                    matchSeen = false;
                    say("a match loads: " + (isUp ? "connection closed" : "no connection") + ", " + held());
                    drop("match");
                }
                if (playing && !matchSeen) {
                    matchSeen = true;
                    say("in the match: " + held());
                }
                backAt = now;
                return;
            }
            if (match) {
                if (now - backAt < BACK_MS) {
                    return;
                }
                match = false;
                tries = 0;
                tryAt = 0;
                say("back from the match: " + held());
            }
            if (look && !who(now)) {
                return;
            }
            if (user == "") {
                return;
            }
            work(now);
        }

        private function held():String {
            var n:int = 0;
            for (var k:String in sets) {
                n += sets[k].sets.length;
            }
            return complete ? n + " sets known" : "sets unknown";
        }

        // the player logged in; another one, or none for a while: everything is forgotten. False: nobody
        private function who(now:int):Boolean {
            var name:String = "";
            var u:Object = ExternalInterface.call("MaxisChat.GetLocalUser");
            if (u != null && u.m_persona != null) {
                name = String(u.m_persona);
            }
            if (name == "") {
                if (user != "") {
                    if (goneSince < 0) {
                        goneSince = now;
                    }
                    if (now - goneSince >= GONE_MS) {
                        forget("");
                    }
                }
                return false;
            }
            goneSince = -1;
            if (name != user) {
                forget(name);
            }
            return true;
        }

        private function forget(name:String):void {
            drop();
            user = name;
            goneSince = -1;
            sets = {};
            recs = {};
            recsAt = {};
            notes = {};
            answers = {};
            complete = false;
            stale = false;
            tries = 0;
            tryAt = 0;
            count++;
            say(name == "" ? "logged out" : "logged in");
        }

        // ---- the connection ----

        private function work(now:int):void {
            var look:Boolean = (!complete || stale) && tries < TRIES && now >= tryAt;
            if (!isUp) {
                if (jobs.length > 0 || look) {
                    open(now);
                }
                return;
            }
            if (now - movedAt > WAIT_MS) {
                say("no answer");
                drop();
                tries++;
                tryAt = now + RETRY_MS;
                return;
            }
            if (!chan.isOpen || busy != null || getting) {
                return;
            }
            if (jobs.length > 0) {
                busy = jobs.shift();
                if (!chan.call(busy.call, busy.args)) {
                    drop();
                }
                movedAt = now;
            } else if (look) {
                if (now - getAt >= GET_MS) {
                    if (fresh == null) {
                        fresh = {};
                        from = "";
                    }
                    getting = true;
                    getAt = now;
                    movedAt = now;
                    chan.call("itemsets.get", {from: from});
                }
            } else {
                close();
            }
        }

        private function open(now:int):void {
            if (chan == null) {
                chan = new ServerChannel();
                chan.on("hello", onHello);
                chan.on("itemsets.state", onState);
                chan.on("itemsets.done", onDone);
                chan.on("itemsets.recommended", onRecommended);
            }
            isUp = true;
            movedAt = now;
            // through the tunnel the server knows the player by the session; a name it couldn't take isn't sent
            chan.open(plain(user) ? user : "");
        }

        private function close():void {
            isUp = false;
            if (chan != null) {
                chan.close();
            }
        }

        // closes and gives up what was under way: a change that was sent may have reached the server
        private function drop(why:String = "lost"):void {
            close();
            if (busy != null && busy.call != "itemsets.recommended") {
                stale = true;
            }
            var left:Array = busy != null ? [busy].concat(jobs) : jobs;
            busy = null;
            jobs = [];
            for each (var j:Object in left) {
                if (j.id != 0) {
                    answers[j.id] = {ok: false, reason: why};
                }
            }
            fresh = null;
            getting = false;
        }

        // at every connect: a call sent on a connection that broke is not sent again (it may have arrived)
        private function onHello(d:Object):void {
            movedAt = getTimer();
            if (busy != null || getting) {
                if (busy != null) {
                    if (busy.call != "itemsets.recommended") {
                        stale = true;
                    }
                    finish(false, "lost");
                }
                getting = false;
                fresh = null;
            }
        }

        private function onState(d:Object):void {
            movedAt = getTimer();
            var why:String = d.error != null ? String(d.error.reason) : "";
            var shaper:String = String(d.shaper);
            if (why != "store" && shaper != "" && d.sets is Array) {
                var s:Object = d.sets.length > 0 ? {shaper: shaper, marked: int(d.marked), sets: d.sets} : null;
                put(sets, shaper, s);
                if (fresh != null) {
                    put(fresh, shaper, s);
                }
                count++;
            }
            if (busy != null && busy.call != "itemsets.recommended" && (shaper == busy.args.shaper || why == "shaper")) {
                finish(why == "", why);
            }
        }

        private static function put(into:Object, shaper:String, s:Object):void {
            if (s != null) {
                into[shaper] = s;
            } else {
                delete into[shaper];
            }
        }

        private function onDone(d:Object):void {
            movedAt = getTimer();
            if (!getting) {
                return;
            }
            getting = false;
            from = d != null && d.next != null ? String(d.next) : "";
            if (from != "") {
                return; // the rest in GET_MS
            }
            sets = fresh;
            fresh = null;
            complete = true;
            stale = false;
            tries = 0;
            count++;
            say(held());
        }

        private function onRecommended(d:Object):void {
            movedAt = getTimer();
            if (d.groups is Array) {
                recs[String(d.shaper)] = d.groups;
                count++;
            }
            if (busy != null && busy.call == "itemsets.recommended") {
                finish(true, "");
            }
        }

        private function finish(ok:Boolean, reason:String):void {
            if (busy.id != 0) {
                answers[busy.id] = {ok: ok, reason: reason};
            }
            busy = null;
        }

        // whether a shaper's recommended items are being asked for
        private function asked(shaper:String):Boolean {
            for each (var j:Object in busy != null ? jobs.concat([busy]) : jobs) {
                if (j.call == "itemsets.recommended" && j.args.shaper == shaper) {
                    return true;
                }
            }
            return false;
        }

        // digits, letters, '_' and '-' only (a persona name), at most 64
        private static function plain(s:String):Boolean {
            for (var i:int = 0; i < s.length; i++) {
                var c:int = s.charCodeAt(i);
                if (!((c >= 48 && c <= 57) || (c >= 65 && c <= 90) || (c >= 97 && c <= 122) || c == 95 || c == 45)) {
                    return false;
                }
            }
            return s.length <= 64;
        }

        // ---- the stage ----

        private function findContainer():Boolean {
            if (container != null && container.stage != null) {
                return true;
            }
            container = null;
            if (stageRef == null) {
                var inj:Object = getDefinitionByName(INJECTOR);
                var sc:Object = inj.getInstance(getDefinitionByName(STAGE_CONTROLLER) as Class);
                if (sc == null || sc.stage == null) {
                    return false;
                }
                stageRef = sc.stage as Stage;
            }
            for (var i:int = 0; i < stageRef.numChildren; i++) {
                var ch:DisplayObject = stageRef.getChildAt(i);
                if (short(getQualifiedClassName(ch)) == "UIContainer") {
                    container = ch as DisplayObjectContainer;
                }
            }
            return container != null;
        }

        // whether a canvas of the game's container holds an object of a class
        private function holds(canvas:String, cls:String):Boolean {
            var c:DisplayObjectContainer = container.getChildByName(canvas) as DisplayObjectContainer;
            return c != null && has(c, cls, WALK_DEPTH);
        }

        private static function has(o:DisplayObjectContainer, cls:String, depth:int):Boolean {
            for (var i:int = 0; i < o.numChildren; i++) {
                var ch:DisplayObject = o.getChildAt(i);
                if (ch == null) {
                    continue;
                }
                if (short(getQualifiedClassName(ch)) == cls || short(getQualifiedSuperclassName(ch)) == cls) {
                    return true;
                }
                if (depth > 1 && ch is DisplayObjectContainer && !(ch is Loader) &&
                    has(ch as DisplayObjectContainer, cls, depth - 1)) {
                    return true;
                }
            }
            return false;
        }

        private static function short(q:String):String {
            if (q == null) {
                return "";
            }
            var i:int = q.lastIndexOf("::");
            return i >= 0 ? q.substr(i + 2) : q.substr(q.lastIndexOf(".") + 1);
        }
    }
}
