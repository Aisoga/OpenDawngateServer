// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The Options menu's HUD scale: a panel "HUD Scale" of its own in the GAME tab's right column, under Mouse Sensitivity
// and Screen Edge Scroll Speed, with a dropdown Auto, 80 %, 90 %, 100 %, 110 %, 125 %, 150 % (Auto is the default).
//
// DragGrabOption (the class the setup places on the tab movie's root) calls make() with the tab's root once its own box
// is made, so this class is part of the same compiled code. The three hidden check boxes OptionHudScaleBit0..2 are
// OptionCodeDropdown's; the panel, its header and the dropdown, and the new layout of the column, OptionsLayout's.
//
// The code (bit 0 = OptionHudScaleBit0): 0 Auto, 1 80 %, 2 90 %, 3 100 %, 4 110 %, 5 125 %, 6 150 %; 7 is unused and
// shows (and means) Auto. All off is Auto, so a player who never opens the setting, a Preferences.prop written before
// it existed and RESET TO DEFAULTS all give Auto. Nothing in this movie applies the scale: the HUD's own class reads the
// three options in the match (Options.GetGameSettings).
//
// The panel's header is the locale line ^Options!0x5e70f004 (the setup's locale package); where the copy lacks it, the
// English text below.
package {
    import flash.display.DisplayObjectContainer;

    public class HudScaleOption {
        private static const BITS:Array = ["OptionHudScaleBit0", "OptionHudScaleBit1", "OptionHudScaleBit2"];
        private static const ROWS:Array = ["Auto", "80 %", "90 %", "100 %", "110 %", "125 %", "150 %"];
        private static const CODES:Array = [0, 1, 2, 3, 4, 5, 6];  // each row's code
        private static const FALLBACK:int = 0;                     // an unused code (7) shows Auto
        private static const MENU:String = "hudScaleMenu";         // our dropdown's name (no game name)
        private static const KEY:String = "^Options!0x5e70f004";
        private static const LABEL:String = "HUD Scale";

        public static function make(root:DisplayObjectContainer, late:Boolean):void {
            var o:OptionCodeDropdown = OptionCodeDropdown.make(root, late, BITS, CODES, FALLBACK);
            if (o == null) {
                return;
            }
            var place:Object = OptionsLayout.game(root, KEY, LABEL);
            // the dropdown across the panel is the GRAPHICS tab's DDMenu (as "Mode"'s); without that tab, the gameplay
            // tab's own, narrower
            OptionsLayout.whenGraphics(root, function(g:Object):void {
                o.attach(OptionsLayout.dropdownAt(root, Object(g.displayModes).constructor as Class, place), ROWS, MENU);
            }, function():void {
                o.attach(OptionsLayout.dropdownAt(root, null, place), ROWS, MENU);
            });
        }
    }
}
