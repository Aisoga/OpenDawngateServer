// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// New players in the custom game lobby: the sprout behind a new player's name, the new player's own check box "Show
// that I'm new", and the prompt with the new-player rule that everyone else agrees to before the game.
//
// LobbyReady owns it, draws it on its overlay and hands it the server's state (server/internal/blaze/newplayers.go):
//     lobby.enter {newPlayers: 1}                         -> the server: this class has the prompt
//     lobby.setNewVisible {visible}, lobby.agreeNew       -> the server
//     lobby.state {players: [{name, new?}],
//                  newPlayers?: {ask: [names]} or {own: {visible}}}   <- the server
// Nothing is decided here: the check box shows what the server last said, a click only asks, and whether someone has to
// agree is the server's word alone. Without newPlayers in the state (an older server, the feature off, nobody new) this
// class draws nothing.
//
// The prompt is the client's own popup (maxis.popup.BinaryPopup, from the container's CreateBinaryPopup), so the window's
// size, the scrim and the focus are the client's work. Its text goes in as plain text: the names are what players chose.
//
// A long name is cut before the sprout, and the sprout stands before the tile's owner crown and kick X. The name's field
// is the game's own, so the name is put back as soon as the sprout leaves it.
package {
    import flash.display.DisplayObject;
    import flash.display.Sprite;
    import flash.events.MouseEvent;
    import flash.geom.Point;
    import flash.geom.Rectangle;
    import flash.text.TextField;
    import flash.text.TextFormat;
    import flash.utils.getDefinitionByName;

    import opendawngate.ServerChannel;
    import opendawngate.Sprout;

    public class NewPlayers {
        private static const COMMON:String = "maxis.constants.Common";
        private static const CHECK_CLASS:String = "MSCCheckBox001";
        // the texts
        private static const CHECK_LABEL:String = "Show that I'm new";
        private static const TITLE:String = "New player";
        private static const AGREE:String = "I agree";
        private static const BACK:String = "Back";
        private static const RULE:String = "Targeting a new player on purpose counts as ruining the game and gives a " +
            "strike, for example switching lanes or rotating just to kill them over and over. Simply beating them in " +
            "lane is fine.";
        private static const NAME_MAX:int = 32;      // characters of a name in the prompt
        // the sprout on a tile, in the overlay's units
        private static const SIZE:int = 22;
        private static const GAP:int = 6;            // after the end of the name's text
        private static const RISE:int = 12;          // its top above the middle of the name's line
        private static const ACTION_GAP:int = 4;     // before the box of the crown and the X
        private static const ACTION_WIDTH:int = 32;  // that box, when the tile doesn't tell where it is
        // the check box: the box is 30 before the label's field, as on the ready mark; the label ends 10 before READY
        // (a guest) or before the end of the own column, on the Join buttons' line above the footer (the host)
        private static const LABEL_COLOR:uint = 0xD0D0D0;
        private static const BOX_BEFORE:int = 30;
        private static const END_GAP:int = 10;
        private static const JOIN_ABOVE:int = 51;    // the middle of the Join buttons' line above START's
        // the popup: its text begins higher than the class puts it, so that four lines and more end above the buttons
        private static const INFO_Y:int = 60;
        private static const INFO_PAD:int = 34;

        public var asked:Array = [];                 // the new players the server asks this player to agree about
        private var own:* = undefined;               // the own sprout's visible, or undefined: not a new player
        private var channel:ServerChannel;
        private var say:Function;
        private var sprouts:Object = {};             // a tile's key -> {mark, field, width: the field's own, set: as
                                                     // last put, text, textWidth: as measured}
        private var off:Boolean = false;             // no more sprouts in this session
        private var check:Sprite = null;             // the check box with its label
        private var checkBox:Object = null;
        private var checkLabel:TextField = null;
        private var popup:Object = null;
        private var onAgree:Function = null;

        public function NewPlayers(channel:ServerChannel, say:Function) {
            this.channel = channel;
            this.say = say;
        }

        // lobby.state's newPlayers
        public function setState(s:Object):void {
            var names:Array = s != null ? s.ask as Array : null;
            asked = [];
            for each (var n:* in names) {
                asked.push(String(n).substr(0, NAME_MAX));
            }
            own = s != null && s.own != null ? s.own.visible === true : undefined;
            if (popup == null) {
                return;
            }
            try {
                if (asked.length == 0) {
                    closePopup();
                } else {
                    fillPopup();
                    popup.validateNow();
                    centre();
                }
            } catch (err:Error) {
                say("the prompt: " + err.message);
                closePopup();
            }
        }

        // the lobby closed: everything goes, the state with it
        public function detach():void {
            closePopup();
            var keys:Array = [];
            for (var key:String in sprouts) {
                keys.push(key);
            }
            for each (key in keys) {
                clear(key);
            }
            sprouts = {};
            if (check != null) {
                check.removeEventListener(MouseEvent.CLICK, onCheck);
                remove(check);
            }
            check = null;
            checkBox = null;
            checkLabel = null;
            asked = [];
            own = undefined;
        }

        // ---- the sprout on a tile ----

        // draws the sprout behind the name of the card in the tile `key`; its cell is for the place alone. An exception
        // ends the sprouts, not the rest of the tiles' drawing.
        public function mark(key:String, overlay:Sprite, card:Object, cell:DisplayObject):void {
            if (off) {
                return;
            }
            try {
                place(key, overlay, card, cell);
            } catch (err:Error) {
                off = true;
                say("a sprout: " + err.message);
                clear(key);
            }
        }

        private function place(key:String, overlay:Sprite, card:Object, cell:DisplayObject):void {
            var field:TextField = LobbyReady.firstText(card.playerName as DisplayObject);
            if (field == null || field.stage == null || field.scaleY == 0 || field.height <= 0) {
                clear(key);
                return;
            }
            var m:Object = sprouts[key];
            if (m != null && m.field !== field) {
                clear(key);
                m = null;
            }
            if (m == null) {
                m = {mark: new Sprout(SIZE), field: field, full: "", cut: null, room: 0, width: 0};
                sprouts[key] = m;
                overlay.addChildAt(m.mark, 0); // under the draft board and the rules' editor
            }
            // from the field's own units to the overlay's: the layout scales the label into its row
            var r:Rectangle = field.getBounds(overlay);
            var sc:Number = r.height / (field.height / field.scaleY);
            var limit:Number = actionsLeft(card, cell, overlay) - ACTION_GAP - SIZE;
            fit(m, (limit - GAP - r.x) / sc - 2);
            m.mark.x = r.x + (2 + m.width) * sc + GAP;
            m.mark.y = r.y + (2 + field.textHeight / 2) * sc - RISE;
        }

        // Cuts the name to `room` of the field's own units, by its text: the layout scales the label by its field's width,
        // so a narrower field would come back with larger letters at the game's next layout.
        private static function fit(m:Object, room:Number):void {
            var f:TextField = m.field;
            if (m.cut != null && f.text == m.cut) {
                if (Math.abs(room - m.room) < 0.5) {
                    return;
                }
                f.text = m.full;
            }
            m.full = f.text; // the game's own text
            m.cut = null;
            m.room = room;
            m.width = f.textWidth;
            for (var n:int = m.full.length - 1; n > 0 && m.width > room; n--) {
                m.cut = m.full.substr(0, n);
                f.text = m.cut;
                m.width = f.textWidth;
            }
        }

        // takes the sprout off the tile `key` and gives the name back what was cut
        public function clear(key:String):void {
            var m:Object = sprouts[key];
            if (m == null) {
                return;
            }
            delete sprouts[key];
            try {
                if (m.cut != null && m.field.text == m.cut) {
                    m.field.text = m.full;
                }
            } catch (err:Error) { // the game dropped the tile
            }
            remove(m.mark);
        }

        // where the tile's box of the crown and the X begins, on the overlay
        private static function actionsLeft(card:Object, cell:DisplayObject, overlay:Sprite):Number {
            var right:Number = cell.getBounds(overlay).right;
            try {
                var box:DisplayObject = card.playerOwnerIconProxy.parentContainer as DisplayObject;
                var x:Number = overlay.globalToLocal(box.localToGlobal(new Point(0, 0))).x;
                if (x > right - 3 * ACTION_WIDTH && x < right) {
                    return x;
                }
            } catch (err:Error) {
            }
            return right - ACTION_WIDTH;
        }

        private static function remove(d:DisplayObject):void {
            if (d.parent != null) {
                d.parent.removeChild(d);
            }
        }

        // ---- the new player's own check box ----

        // `start` is START's place on the overlay, `column` the tile whose right edge ends the host's own column (null: a
        // guest); on: the lobby is up and no draft runs
        public function drawOwn(overlay:Sprite, start:Rectangle, column:DisplayObject, on:Boolean):void {
            if (own === undefined || !on || start == null || start.width <= 0) {
                if (check != null) {
                    check.visible = false;
                }
                return;
            }
            if (check == null) {
                makeCheck();
                overlay.addChildAt(check, 0);
            }
            if (checkBox.selected != own) {
                checkBox.selected = own;
            }
            var end:Number = (column != null ? column.getBounds(overlay).right : start.x) - END_GAP;
            var mid:Number = start.y + start.height / 2 + (column != null ? -JOIN_ABOVE : 1);
            check.x = Math.round(end - checkLabel.textWidth - 2 - BOX_BEFORE);
            check.y = Math.round(mid - 13);
            check.visible = true;
        }

        private function makeCheck():void {
            var c:Object = new (getDefinitionByName(CHECK_CLASS) as Class)();
            c.mouseEnabled = false;
            c.mouseChildren = false;
            c.label = "";
            c.scrollRect = new Rectangle(0, 0, 26, 26); // the box only, as on the ready mark
            var tf:TextField = new TextField();
            tf.embedFonts = true;
            tf.selectable = false;
            tf.mouseEnabled = false;
            tf.defaultTextFormat = new TextFormat("$Body", 14, LABEL_COLOR);
            tf.width = 200;
            tf.height = 22;
            tf.text = CHECK_LABEL;
            tf.width = tf.textWidth + 6;
            tf.x = BOX_BEFORE;
            tf.y = 11 - tf.textHeight / 2;
            check = new Sprite();
            check.graphics.beginFill(0, 0); // the box and the label take the click together
            check.graphics.drawRect(0, 0, tf.x + tf.width, 26);
            check.graphics.endFill();
            check.addChild(c as DisplayObject);
            check.addChild(tf);
            check.addEventListener(MouseEvent.CLICK, onCheck, false, 0, false);
            checkBox = c;
            checkLabel = tf;
        }

        // asks for the other state; the box follows the server's answer
        private function onCheck(e:MouseEvent):void {
            if (own !== undefined) {
                channel.call("lobby.setNewVisible", {visible: !own});
            }
        }

        // ---- the prompt ----

        // opens the prompt; agreed() runs after "I agree" and the agreement's call
        public function openPrompt(agreed:Function):void {
            if (asked.length == 0) {
                return;
            }
            if (popup != null) {
                if (popup.parent != null) {
                    return;
                }
                closePopup(); // the container dropped it
            }
            try {
                var p:Object = getDefinitionByName(COMMON).GetContainer().CreateBinaryPopup();
                popup = p;
                onAgree = agreed;
                p.Title = TITLE;
                p.mcInfo.y = INFO_Y;
                p.mcInfo.defaultTextFormat = new TextFormat("$Header", 14, 0xFFFFFF, null, null, null, null, null, "center",
                    null, null, null, 2);
                p.OptionPad = INFO_PAD;
                p.GetOption(0)["label"] = AGREE;
                p.GetOption(1)["label"] = BACK;
                fillPopup();
                p.OnClose = function (index:int, data:Object):void { onClosed(p, index); };
                p.Open();
            } catch (err:Error) {
                say("the prompt: " + err.message);
                closePopup();
            }
        }

        private function fillPopup():void {
            var want:String = names(asked) + "\n" + RULE;
            if (popup.mcInfo.text != want) {
                popup.mcInfo.text = want;
            }
        }

        // "A is new.", "A and B are new.", "A, B and C are new."
        private static function names(a:Array):String {
            if (a.length == 1) {
                return a[0] + " is new.";
            }
            return a.slice(0, a.length - 1).join(", ") + " and " + a[a.length - 1] + " are new.";
        }

        // the window's middle again, as the popup's own Open: its height went with the text
        private function centre():void {
            var c:Object = getDefinitionByName(COMMON);
            popup.x = c.sScreenWidth * 0.5 - popup.mcBackground.width * 0.5;
            popup.y = c.sScreenHeight * 0.5 - popup.mcBackground.height * 0.5;
        }

        // a button (0: agree, 1: back), or the popup closed some other way
        private function onClosed(p:Object, index:int):void {
            if (p !== popup) {
                return;
            }
            var agreed:Function = onAgree;
            popup = null;
            onAgree = null;
            try {
                if (index == 0 && asked.length > 0 && channel.call("lobby.agreeNew") && agreed != null) {
                    agreed();
                }
            } catch (err:Error) {
                say("the prompt: " + err.message);
            }
        }

        // closes it without an answer
        private function closePopup():void {
            var p:Object = popup;
            popup = null;
            onAgree = null;
            if (p == null) {
                return;
            }
            try {
                p.OnClose = null;
                if (p.parent != null) {
                    p.Close();
                }
            } catch (err:Error) {
                say("the prompt: " + err.message);
            }
        }
    }
}
