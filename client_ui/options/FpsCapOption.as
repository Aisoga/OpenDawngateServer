// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The Options menu's frame rate limit (60, 100, 120, 144, 165, 240; 100 is the game's own limit and the default): a
// panel "Frame Rate Limit" with its dropdown in the GRAPHICS tab, under "Screen Size" and "Mode".
//
// DragGrabOption (the class the setup places on the gameplay tab movie's root) calls make() with that root once its own
// box is made, so this class is part of the same compiled code. The choice is stored in three hidden check boxes of the
// gameplay tab, OptionFpsCapBit0..2 (a 3-bit code, all off = 100): the game's Options code saves only that tab's boxes,
// so they stay there wherever the dropdown is (OptionCodeDropdown). The dropdown and its panel are made in the GRAPHICS
// tab's movie once it is loaded (OptionsLayout). The GRAPHICS tab's RESET TO DEFAULTS sets 100; the gameplay tab's
// leaves the limit as it is. The exe reads the three stored options and limits the frame rate in the foreground; the
// background's 30 stays.
//
// The panel's header is the locale line ^Options!0x5e70f002 (the setup's locale package); where the copy lacks it, the
// English text below.
package {
    import flash.display.DisplayObjectContainer;

    public class FpsCapOption {
        private static const BITS:Array = ["OptionFpsCapBit0", "OptionFpsCapBit1", "OptionFpsCapBit2"];
        private static const RATES:Array = [60, 100, 120, 144, 165, 240];  // the dropdown's items, in order
        private static const CODES:Array = [1, 0, 2, 3, 4, 5];              // each item's code (the exe's table)
        private static const FALLBACK:int = 0;                              // an unused code shows 100
        private static const MENU:String = "fpsLimitMenu";                  // our dropdown's name (no game name)
        private static const KEY:String = "^Options!0x5e70f002";
        private static const LABEL:String = "Frame Rate Limit";

        public static function make(root:DisplayObjectContainer, late:Boolean):void {
            var o:OptionCodeDropdown = OptionCodeDropdown.make(root, late, BITS, CODES, FALLBACK);
            if (o == null) {
                return;
            }
            o.keepThrough(Object(root).resetBtn); // the gameplay tab's RESET TO DEFAULTS isn't this control's
            var rows:Array = [];
            for (var i:int = 0; i < RATES.length; i++) {
                rows.push(RATES[i] + " fps");
            }
            OptionsLayout.whenGraphics(root, function(g:Object):void {
                var m:Object = OptionsLayout.graphics(g, KEY, LABEL, MENU);
                if (m != null) {
                    o.attach(m, rows, MENU);
                    o.resetAfter(g.resetBtn); // the GRAPHICS tab's RESET TO DEFAULTS: 100
                }
            });
        }
    }
}
