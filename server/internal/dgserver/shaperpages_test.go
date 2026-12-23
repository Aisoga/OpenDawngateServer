package dgserver

import "testing"

// M45: --shaper-pages takes 0 to 10, at most 255 pages together with the shared ones (C8 09's count byte), and not
// while --start-pages leaves pages to buy, whose button the game would hide.
func TestShaperPagesFlag(t *testing.T) {
	for _, c := range []struct {
		args []string
		want int
	}{
		{nil, 0},
		{[]string{"--shaper-pages", "0"}, 0},
		{[]string{"--shaper-pages", "10"}, 0},
		{[]string{"--shaper-pages", "11"}, 2},
		{[]string{"--shaper-pages", "-1"}, 2},
		{[]string{"--perk-pages", "245"}, 0},
		{[]string{"--perk-pages", "246"}, 2},
		{[]string{"--perk-pages", "255", "--shaper-pages", "0"}, 0},
		{[]string{"--start-pages", "1"}, 2},
		{[]string{"--start-pages", "10"}, 0},
		{[]string{"--start-pages", "1", "--shaper-pages", "0"}, 0},
	} {
		if code := Main(append(append([]string(nil), c.args...), "--print-ports")); code != c.want {
			t.Errorf("%v: exit code %d, want %d", c.args, code, c.want)
		}
	}
}
