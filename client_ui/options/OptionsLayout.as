// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// Where our controls sit in the Options menu, and the panels they sit in.
//
// GAME tab (game(), its root is the movie this code is in): the right column is laid out again at run time, EA's own
// pieces moved and their panels resized (the panels are 28 x 28 sprites with a scaling grid, as EA scales them; no
// byte of EA's changes):
//   - "Mouse Sensitivity (in game)": its panel only as tall as its slider needs;
//   - "Screen Edge Scroll Speed": its slider and the grab-style drag scroll box under it;
//   - a third panel of ours, "HUD Scale", with the HUD scale's dropdown across the panel (as the GRAPHICS tab's "Mode"
//     panel holds its one dropdown);
// equal gaps, the column's bottom edge on the Options list's (the left panel's) bottom edge.
// GRAPHICS tab (graphics(), found at run time beside the gameplay tab): a third panel in the right column under
// "Screen Size" and "Mode", "Frame Rate Limit", made as "Mode" is (the tab's own header label and dropdown classes, the
// same places in the panel, 106 lower).
//
// New panels are the gameplay tab movie's own panel body and header bar symbols (characters 74 and 77, bound to
// OptPanelBody and OptPanelBar by the setup's SymbolClass tag; the GRAPHICS tab's 84 and 87 are the same 28 x 28 art)
// with the colour transform of the panel they copy (EA darkens the body and tints the bar where it places them). The
// dropdowns open upwards, inside the dialog. Should a piece be missing (another movie), the tab keeps EA's layout and the
// HUD scale's dropdown goes where HUDSCALE2 put it; every such case writes one Assert line ("OptionsLayout: ...").
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.MovieClip;
    import flash.events.TimerEvent;
    import flash.external.ExternalInterface;
    import flash.geom.ColorTransform;
    import flash.utils.Timer;
    import flash.utils.getDefinitionByName;

    public class OptionsLayout {
        private static const VERBOSE:Boolean = false; // a probe build logs every step as an Assert line
        private static const DROPDOWN:String = "GameSettings_OptionDropdown"; // the gameplay tab's own dropdown
        private static const GAP:Number = 14;        // between two panels of the column (GRAPHICS: 16; GAME had 18)
        private static const MOUSE_H:Number = 92;    // Mouse Sensitivity: header 28, value text, slider, margin
        private static const EDGE_H:Number = 124;    // Screen Edge Scroll Speed: header, value, slider, drag box
        private static const MIN_HUD_H:Number = 80;  // the HUD Scale panel at least (header, DDMenu 31, margins)
        private static const LABEL_DY:Number = 4;    // a header label 4 under its bar's top (EA's)
        private static const SLIDER_DY:Number = 57;  // a slider 57 under its panel's top (value text 17 above it)
        private static const BOX_DY:Number = 38;     // the drag scroll box under the edge scroll slider (HUDSCALE2's)
        private static const DROP_DY:Number = 43;    // a lone dropdown under its bar's top ("Mode": 167 -> 210)
        private static const DROP_INSET:Number = 10; // and in from the panel's left edge ("Mode": 602 -> 612)
        private static const NARROW:Number = 160;    // the gameplay tab's own dropdown at most (NPC Health Bars: 158)
        // GRAPHICS: the third panel 106 under "Mode" (bar 167, body 194.3, label 171, dropdown 210 -> 273, 300.3, 277,
        // 316), the same size (the bars and bodies 9.893 wide = 277 px, the body 2.215 high = 62 px)
        private static const G_DY:Number = 106;
        private static const G_X:Number = 602;
        private static const G_BAR_Y:Number = 167;
        private static const G_BODY_Y:Number = 194.3;
        private static const G_SCALE_X:Number = 9.893005;
        private static const G_BODY_SCALE_Y:Number = 2.215149;
        private static const G_POLL_MS:int = 100;    // looking for the GRAPHICS tab's movie every 0.1 s
        private static const G_POLLS:int = 1200;     // for 2 minutes at most

        // The GAME tab's panels' colour transforms (the fallback for the GRAPHICS panel).
        private static var bodyLook:ColorTransform = null;
        private static var barLook:ColorTransform = null;

        // GAME: lays out the right column, makes the HUD Scale panel and returns the place of its dropdown
        // ({x, y, width}; HUDSCALE2's place when the column isn't EA's). The dropdown itself is the GRAPHICS tab's
        // DDMenu (dropdownAt, once that tab is found): the gameplay tab's own dropdown stretches its arrow when wide.
        public static function game(root:DisplayObjectContainer, key:String, text:String):Object {
            var r:Object = root;
            try {
                var bodies:Array = [], bars:Array = [];
                var left:DisplayObject = null;
                for (var i:int = 0; i < root.numChildren; i++) {
                    var c:DisplayObject = root.getChildAt(i);
                    if (c is OptPanelBody) {
                        if (c.x > 300) {
                            bodies.push(c);
                        } else {
                            left = c;
                        }
                    } else if (c is OptPanelBar && c.x > 300) {
                        bars.push(c);
                    }
                }
                bodies.sortOn("y", Array.NUMERIC);
                bars.sortOn("y", Array.NUMERIC);
                if (bodies.length != 2 || bars.length != 2 || left == null || r.mouseSpeed == null ||
                    r.edgeScrollSpeed == null || r.__id0_ == null || r.__id1_ == null) {
                    note("GAME: not EA's column (" + bodies.length + " bodies, " + bars.length + " bars)");
                    return FALLBACK;
                }
                bodyLook = bodies[1].transform.colorTransform;
                barLook = bars[1].transform.colorTransform;
                var top:Number = bars[0].y;
                var bottom:Number = left.y + left.height;
                var hudH:Number = bottom - top - MOUSE_H - EDGE_H - 2 * GAP;
                if (hudH < MIN_HUD_H) {
                    note("GAME: no room (" + hudH + ")");
                    return FALLBACK;
                }
                // Mouse Sensitivity
                panel(bodies[0], bars[0], r.__id1_, top, MOUSE_H);
                slider(r.mouseSpeed, r.mouseSpeedValue, top);
                // Screen Edge Scroll Speed and the drag scroll box
                var edgeTop:Number = top + MOUSE_H + GAP;
                panel(bodies[1], bars[1], r.__id0_, edgeTop, EDGE_H);
                slider(r.edgeScrollSpeed, r.edgeScrollSpeedValue, edgeTop);
                var box:DisplayObject = root.getChildByName("OptionDragGrab");
                if (box != null) {
                    box.y = r.edgeScrollSpeed.y + BOX_DY;
                }
                // HUD Scale, ours: a copy of the scroll speed panel (its symbols, scale and colour transform)
                var hudTop:Number = edgeTop + EDGE_H + GAP;
                copyPanel(root, bodies[1], bars[1], new OptPanelBody(), new OptPanelBar(), hudTop, hudH / 28);
                header(Object(r.__id0_).constructor as Class, root, key, text, r.__id0_.x, hudTop + LABEL_DY);
                var place:Object = {"x": bodies[1].x + DROP_INSET, "y": hudTop + DROP_DY,
                    "width": bodies[1].width - 2 * DROP_INSET};
                log("GAME: column laid out, HUD panel " + hudTop + "-" + bottom + ", dropdown place " + place.x + "," +
                    place.y + " width " + place.width);
                return place;
            } catch (err:Error) {
                note("GAME: " + err.message);
            }
            return FALLBACK;
        }

        // A dropdown at place on root: of class cls (the GRAPHICS tab's DDMenu), else the gameplay tab's own dropdown
        // no wider than NARROW (its arrow stretches with the width).
        public static function dropdownAt(root:DisplayObjectContainer, cls:Class, place:Object):Object {
            try {
                var m:Object = dropdown(cls != null ? cls : getDefinitionByName(DROPDOWN) as Class);
                m.x = place.x;
                m.y = place.y;
                m.width = cls != null ? place.width : Math.min(place.width, NARROW);
                root.addChild(m as DisplayObject);
                log("dropdown at " + m.x + "," + m.y + " width " + m.width + (cls != null ? "" : " (the tab's own)"));
                return m;
            } catch (err:Error) {
                note("dropdown: " + err.message);
            }
            return null;
        }

        // A panel of the column at top, height h: its body, bar and header label moved, the body resized.
        private static function panel(body:Object, bar:Object, label:Object, top:Number, h:Number):void {
            var dy:Number = label.y - bar.y;
            bar.y = top;
            body.y = top;
            body.scaleY = h / 28;
            label.y = top + (dy > 0 && dy < 20 ? dy : LABEL_DY);
        }

        // A new panel like the template's (its x, scales and colour transforms), its bar and body tops at top.
        private static function copyPanel(root:DisplayObjectContainer, bodyT:Object, barT:Object, body:MovieClip,
                                          bar:MovieClip, top:Number, bodyScaleY:Number):void {
            body.x = bodyT.x;
            body.y = top;
            body.scaleX = bodyT.scaleX;
            body.scaleY = bodyScaleY;
            body.transform.colorTransform = bodyT.transform.colorTransform;
            root.addChild(body);
            bar.x = barT.x;
            bar.y = top;
            bar.scaleX = barT.scaleX;
            bar.scaleY = barT.scaleY;
            bar.transform.colorTransform = barT.transform.colorTransform;
            root.addChild(bar);
        }

        // A slider and its value text, the slider SLIDER_DY under the panel's top, the text as far above it as before.
        private static function slider(s:Object, value:Object, top:Number):void {
            var dy:Number = value != null ? s.y - value.y : 0;
            s.y = top + SLIDER_DY;
            if (value != null) {
                value.y = s.y - dy;
            }
        }

        // HUDSCALE2's place, should the column not be EA's: right-aligned in the scroll speed panel.
        private static const FALLBACK:Object = {"x": 770, "y": 278, "width": 100};

        // Calls fn(graphics tab root) once the GRAPHICS tab's movie is there (the Options movie loads all its tabs
        // when the game UI starts; the order of their loads isn't fixed), or failed() when it never is. from: the
        // gameplay tab's root. A timer, not ENTER_FRAME: the tabs are off the stage until the menu is first shown.
        public static function whenGraphics(from:DisplayObjectContainer, fn:Function, failed:Function = null):void {
            var g0:Object = findGraphics(from);
            if (g0 != null) {
                log("GRAPHICS found at once");
                fn(g0);
                return;
            }
            var t:Timer = new Timer(G_POLL_MS, G_POLLS);
            var tick:Function = function(e:TimerEvent):void {
                var g:Object = findGraphics(from);
                if (g != null) {
                    t.stop();
                    t.removeEventListener(TimerEvent.TIMER, tick);
                    log("GRAPHICS found after " + t.currentCount + " polls");
                    fn(g);
                } else if (t.currentCount >= G_POLLS) {
                    t.removeEventListener(TimerEvent.TIMER, tick);
                    note("GRAPHICS: no tab movie found (" + chain(from) + ")");
                    if (failed != null) {
                        failed();
                    }
                }
            };
            t.addEventListener(TimerEvent.TIMER, tick, false, 0, false);
            t.start();
        }

        // The tabs: Options -> mcOptions.emptyMC -> one holder per tab -> its Loader -> the tab movie's root. Searched
        // only in the holder of the same set as this gameplay root's: Options' Init runs more than once (the probe saw
        // two sets of tab movies under one emptyMC, the first unused), and another set's GRAPHICS tab must not be taken.
        // The set's holders are consecutive (tab0 GRAPHICS, tab1 AUDIO, tab2 GAME, ...): GRAPHICS is two before ours,
        // and emptyMC.tab0 when ours is emptyMC.tab2 (the latest set).
        private static function findGraphics(from:DisplayObjectContainer):Object {
            try {
                var mine:DisplayObjectContainer = from.parent.parent;
                var holders:DisplayObjectContainer = mine.parent;
                var h:DisplayObjectContainer = null;
                if (Object(holders).tab2 == mine) {
                    h = Object(holders).tab0 as DisplayObjectContainer;
                } else {
                    h = holders.getChildAt(holders.getChildIndex(mine) - 2) as DisplayObjectContainer;
                }
                return h != null ? search(h, from, 2) : null;
            } catch (err:Error) {
            }
            return null;
        }

        private static function search(o:DisplayObjectContainer, from:Object, depth:int):Object {
            if (o != from && isGraphics(o)) {
                return o;
            }
            if (depth <= 0) {
                return null;
            }
            var kids:Array = [];
            try {
                for (var i:int = 0; i < o.numChildren; i++) {
                    kids.push(o.getChildAt(i));
                }
            } catch (err:Error) {
            }
            try {
                var content:Object = Object(o).content; // a Loader
                if (content != null && kids.indexOf(content) < 0) {
                    kids.push(content);
                }
            } catch (err:Error) {
            }
            for (var k:int = 0; k < kids.length; k++) {
                var c:DisplayObjectContainer = kids[k] as DisplayObjectContainer;
                if (c != null && c != from) {
                    var g:Object = search(c, from, depth - 1);
                    if (g != null) {
                        return g;
                    }
                }
            }
            return null;
        }

        private static function isGraphics(o:Object):Boolean {
            try {
                return o.displayModes != null && o.refreshRates != null && o.__id1_ != null;
            } catch (err:Error) {
            }
            return false;
        }

        // The names up the gameplay root's parents, for the Assert line.
        private static function chain(from:DisplayObject):String {
            var s:Array = [];
            try {
                for (var o:DisplayObject = from; o != null && s.length < 8; o = o.parent) {
                    s.push(String(o) + ":" + o.name);
                }
            } catch (err:Error) {
            }
            return s.join(" < ");
        }

        // GRAPHICS: the "Frame Rate Limit" panel under "Mode"; returns its dropdown (placed, not yet attached), or null
        // when it is there already or the tab isn't EA's.
        public static function graphics(g:Object, key:String, text:String, name:String):Object {
            try {
                var root:DisplayObjectContainer = g as DisplayObjectContainer;
                if (root == null || root.getChildByName(name) != null) {
                    return null;
                }
                if (Math.abs(g.__id1_.y - 171) > 2 || Math.abs(g.displayModes.y - 210) > 2) {
                    note("GRAPHICS: not EA's tab (Mode at " + g.__id1_.y + ", its dropdown at " + g.displayModes.y + ")");
                    return null;
                }
                // "Mode"'s own body and bar (unnamed: by place) lend their scale and colour transform
                var bodyT:Object = null, barT:Object = null;
                for (var i:int = 0; i < root.numChildren; i++) {
                    var c:DisplayObject = root.getChildAt(i);
                    if (c is MovieClip && Math.abs(c.x - G_X) < 1) {
                        if (Math.abs(c.y - G_BODY_Y) < 1) {
                            bodyT = c;
                        } else if (Math.abs(c.y - G_BAR_Y) < 1) {
                            barT = c;
                        }
                    }
                }
                var body:MovieClip = new OptPanelBody();
                var bar:MovieClip = new OptPanelBar();
                if (bodyT != null && barT != null) {
                    copyPanel(root, bodyT, barT, body, bar, 0, bodyT.scaleY);
                    body.y = G_BODY_Y + G_DY;
                    bar.y = G_BAR_Y + G_DY;
                } else {
                    body.x = bar.x = G_X;
                    body.y = G_BODY_Y + G_DY;
                    bar.y = G_BAR_Y + G_DY;
                    body.scaleX = bar.scaleX = G_SCALE_X;
                    body.scaleY = G_BODY_SCALE_Y;
                    if (bodyLook != null) {
                        body.transform.colorTransform = bodyLook;
                        bar.transform.colorTransform = barLook;
                    }
                    root.addChild(body);
                    root.addChild(bar);
                    note("GRAPHICS: Mode's panel not found by place; the GAME tab's look used");
                }
                header(Object(g.__id1_).constructor as Class, root, key, text, g.__id1_.x, g.__id1_.y + G_DY);
                log("GRAPHICS: panel made");
                return dropdownAt(root, Object(g.displayModes).constructor as Class, {"x": g.displayModes.x,
                    "y": g.displayModes.y + G_DY, "width": g.displayModes.width > 0 ? g.displayModes.width : 255});
            } catch (err:Error) {
                note("GRAPHICS: " + err.message);
            }
            return null;
        }

        // A header label of the tab's own class (Hdr2Label), its text our locale line when the copy has it.
        private static function header(cls:Class, root:DisplayObjectContainer, key:String, text:String, x:Number,
                                       y:Number):void {
            var t:Object = new cls();
            try {
                t["componentInspectorSetting"] = true;
            } catch (err:Error) {
            }
            t.autoSize = "none";
            t.enabled = true;
            t.text = translates(key) ? key : text;
            t.visible = true;
            try {
                t["componentInspectorSetting"] = false;
            } catch (err:Error) {
            }
            t.x = x;
            t.y = y;
            root.addChild(t as DisplayObject);
        }

        private static function translates(key:String):Boolean {
            try {
                var t:Object = ExternalInterface.call("Global.ForceTranslateString", key);
                return t != null && String(t) != "" && String(t).charAt(0) != "^";
            } catch (err:Error) {
            }
            return false;
        }

        // A dropdown of the given class, set up as the tabs set up theirs (__setProp_OptionNpcHealthBars,
        // __setProp_displayModes), opening upwards. Each property in its own try: a class without one keeps its own.
        private static function dropdown(cls:Class):Object {
            var m:Object = new cls();
            var props:Object = {"autoSize": "none", "dropdown": "MSCScrollingList000", "enabled": true,
                "enableInitCallback": false, "focusable": true, "itemRenderer": "MSCListItemRenderer000",
                "menuDirection": "up", "menuMargin": 1, "menuWidth": -1, "menuWrapping": "normal",
                "scrollBar": "MSCScrollBar004", "visible": true};
            set(m, "componentInspectorSetting", true);
            for (var k:String in props) {
                set(m, k, props[k]);
            }
            set(m, "inspectableMenuOffset", {"top": 0, "right": 0, "bottom": 0, "left": 0});
            set(m, "inspectableMenuPadding", {"top": 0, "right": 0, "bottom": 0, "left": 0});
            set(m, "inspectableThumbOffset", {"top": 0, "bottom": 0});
            set(m, "componentInspectorSetting", false);
            return m;
        }

        private static function set(o:Object, k:String, v:Object):void {
            try {
                o[k] = v;
            } catch (err:Error) {
                log("no property " + k);
            }
        }

        private static function note(s:String):void {
            try {
                ExternalInterface.call("Assert", "OptionsLayout: " + s);
            } catch (err:Error) {
            }
        }

        private static function log(s:String):void {
            if (VERBOSE) {
                note(s);
            }
        }
    }
}
