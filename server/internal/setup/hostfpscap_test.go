package setup

import (
	"bytes"
	"testing"

	"dawngate/server/internal/setup/exepatch"
)

// The match host's copy leaves out the frame rate limit and the fixed frame length (it runs no client frame loop) and
// the pause's client side and the Collection's row of skins and the Profile's every shaper; the player's copy has them all.
func TestHostOptionsLeaveTheFrameRateLimit(t *testing.T) {
	mod := bytes.Repeat([]byte{0x5A}, 128)
	host, _, err := exepatch.Patch(exepatch.SyntheticExe(), mod, hostOptions)
	if err != nil {
		t.Fatal(err)
	}
	player, _, err := exepatch.Patch(exepatch.SyntheticExe(), mod, exepatch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h, _ := exepatch.Describe(host)
	p, _ := exepatch.Describe(player)
	// the drag grab and its options table stay as the player's (inert in a host: no Options menu runs there); the
	// HUD scale has no exe piece of its own (HUDSCALE2: only the table's entries)
	if h["draggrab"] != "on" || h["optiontable"] != "on" || h["fpscap"] != "as-shipped" || p["fpscap"] != "on" {
		t.Errorf("host %v, player %v", h, p)
	}
	for _, k := range []string{"pausekey", "pausemenu", "afkhold", "pauseline", "skinrow", "allshapers", "shopsets"} {
		if h[k] != "as-shipped" || p[k] != "on" {
			t.Errorf("%s: host %s, player %s", k, h[k], p[k])
		}
	}
}
