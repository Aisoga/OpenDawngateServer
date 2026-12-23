// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The new player's mark: a pair of leaves on a stem, drawn into a square of the given size (the custom game lobby's
// tiles and the match's scoreboard). The figures below are in a box of 20 units.
//
// Every figure is a Shape of its own whose path begins at the shape's origin: Scaleform joins the paths of one Graphics
// object, and a path that begins elsewhere gets a line from the origin.
package opendawngate {
    import flash.display.Shape;
    import flash.display.Sprite;

    public class Sprout extends Sprite {
        private static const BOX:Number = 20;
        private static const EDGE:uint = 0x10180C;
        private static const STEM:uint = 0x6FA83C;
        private static const LEAF:uint = 0x8FD14F;
        private static const SHADE:uint = 0x5E9E35;
        // the figures: the start, then a control point and an end for each curve
        private static const STEM_PATH:Array = [10, 19, 10.6, 14.5, 10, 11];
        private static const RIGHT:Array = [10, 11, 9.8, 2.4, 18.8, 1.6, 19.4, 10.8, 10, 11];
        private static const LEFT:Array = [10, 14, 1.4, 14.4, 1.2, 6, 9.6, 5.6, 10, 14];
        private static const RIGHT_SHADE:Array = [10, 11, 15, 7.6, 18.8, 1.6, 19.4, 10.8, 10, 11];
        private static const LEFT_LIGHT:Array = [10, 14, 6.2, 8.8, 1.2, 6, 9.6, 5.6, 10, 14];
        private static const LEFT_SHADE:Array = [10, 14, 1.4, 14.4, 1.2, 6, 6.2, 8.8, 10, 14];

        private var unit:Number;

        public function Sprout(size:Number) {
            super();
            mouseEnabled = false;
            mouseChildren = false;
            unit = size / BOX;
            line(STEM_PATH, 2.6, EDGE);
            line(RIGHT, 2.6, EDGE);
            line(LEFT, 2.6, EDGE);
            line(STEM_PATH, 1.7, STEM);
            fill(RIGHT, LEAF);
            fill(RIGHT_SHADE, SHADE);
            fill(LEFT_LIGHT, LEAF);
            fill(LEFT_SHADE, SHADE);
        }

        private function line(p:Array, width:Number, color:uint):void {
            var s:Shape = shape(p);
            s.graphics.lineStyle(width * unit, color, 1, false, "normal", "round", "round");
            curves(s, p);
        }

        private function fill(p:Array, color:uint):void {
            var s:Shape = shape(p);
            s.graphics.beginFill(color, 1);
            curves(s, p);
            s.graphics.endFill();
        }

        private function shape(p:Array):Shape {
            var s:Shape = new Shape();
            s.x = p[0] * unit;
            s.y = p[1] * unit;
            addChild(s);
            return s;
        }

        private function curves(s:Shape, p:Array):void {
            s.graphics.moveTo(0, 0);
            for (var i:int = 2; i + 3 < p.length; i += 4) {
                s.graphics.curveTo((p[i] - p[0]) * unit, (p[i + 1] - p[1]) * unit, (p[i + 2] - p[0]) * unit,
                    (p[i + 3] - p[1]) * unit);
            }
        }
    }
}
