// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The cut corner of the in-match ESC menu's panel (UI/Scaleform/Options/optionsMM.gfx): the panel's own picture has a
// notch of opaque black pixels at its top right; this class masks the panel's frame there, so the world (under the
// menu's own 50 % dim layer) shows through the notch instead of black. The player's choice; the game's bytes stay as
// they are.
//
// PauseMenuButton calls update() every frame. The frame is the panel's first child, a nine-slice symbol (its scaling
// grid x 204.95-208.95, y 43-48.25; the panel has a grid of its own), so its top right corner is drawn 1:1 in the
// menu's coordinates whatever the panel's and the frame's scale: the cut is drawn there, from the frame's bounds in the
// menu, and follows the menu's own animations (the intro, the settings transition, the outro's new panel) and our
// taller frame. Only in a match: the front end's copy of the menu keeps its look.
//
// CUT holds, for the frame picture's rows 0-20, the first column of the notch's black (the picture is 418 x 230
// pixels): the diagonal, the step of the inner line at rows 8-12, the diagonal again down to the right edge at row 20.
// The pixels left of it (the notch's own dark edge) stay, so the cut keeps the art's edge along the diagonal; the top
// and right border lines end where the cut meets them, and below row 20 the right border and its shadow go on as
// drawn.
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.MovieClip;
    import flash.display.Shape;
    import flash.external.ExternalInterface;
    import flash.geom.Rectangle;

    public class PanelCorner {
        private static const WIDTH:Number = 418;  // the frame picture's width
        private static const CUT:Array = [386, 386, 386, 387, 388, 389, 390, 391, 395, 394, 394, 393, 393, 395, 397, 400, 403,
            406, 409, 411, 414];
        private static const MARGIN:Number = 40;  // the mask reaches this far beyond the frame on the other sides

        private var inMatch:int = -1;             // -1 not asked yet, 0 the front end, 1 a match
        private var shape:Shape;
        private var masked:DisplayObject;         // the frame we masked
        private var last:Rectangle;               // the frame's bounds the mask was drawn for

        // The frame: the panel's first child, the one with the frame's scaling grid.
        private static function frameOf(m:MovieClip):DisplayObject {
            for (var i:int = 0; i < m.numChildren; i++) {
                var p:DisplayObjectContainer = m.getChildAt(i) as DisplayObjectContainer;
                if (p == null || p.numChildren < 1) {
                    continue;
                }
                var f:DisplayObject = p.getChildAt(0);
                var g:Rectangle = f.scale9Grid;
                if (g != null && Math.abs(g.y - 43) < 0.5 && Math.abs(g.width - 4) < 0.5) {
                    return f;
                }
            }
            return null;
        }

        public function update(m:MovieClip):void {
            try {
                if (m == null) {
                    return;
                }
                if (inMatch < 0) {
                    inMatch = ExternalInterface.call("OptionsMM.InFrontEnd") == true ? 0 : 1;
                }
                if (inMatch == 0) {
                    return;
                }
                var f:DisplayObject = frameOf(m);
                if (f == null) {
                    return;
                }
                if (shape == null || shape.parent != m) {
                    shape = new Shape();
                    shape.visible = true;
                    m.addChild(shape);
                    last = null;
                }
                var b:Rectangle = f.getBounds(m);
                if (f != masked || last == null || !b.equals(last)) {
                    draw(b);
                    last = b;
                }
                if (f != masked || f.mask != shape) {
                    f.mask = shape;
                    masked = f;
                }
            } catch (err:Error) {
            }
        }

        // Everything of the frame but the notch: a staircase along CUT, in the menu's coordinates (the corner is 1:1).
        private function draw(b:Rectangle):void {
            var x0:Number = b.right - WIDTH;  // the picture's column 0 for the right-hand slice
            var g:Object = shape.graphics;
            g.clear();
            g.beginFill(0xFFFFFF, 1);
            g.moveTo(b.left - MARGIN, b.top - MARGIN);
            g.lineTo(x0 + CUT[0], b.top - MARGIN);
            for (var y:int = 0; y < CUT.length; y++) {
                g.lineTo(x0 + CUT[y], b.top + y);
                g.lineTo(x0 + CUT[y], b.top + y + 1);
            }
            g.lineTo(b.right + MARGIN, b.top + CUT.length);
            g.lineTo(b.right + MARGIN, b.bottom + MARGIN);
            g.lineTo(b.left - MARGIN, b.bottom + MARGIN);
            g.lineTo(b.left - MARGIN, b.top - MARGIN);
            g.endFill();
        }
    }
}
