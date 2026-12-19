package modc

import (
	"reflect"
	"testing"
)

func f32s(v ...float64) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(float32(x))
	}
	return out
}

// TestResample (MOD3 R2 and its rounding): the linear rule on made-up and the reference tables (the first
// mod's): the coarsest precision from the table's own to 4 decimals that keeps different neighbours different.
func TestResample(t *testing.T) {
	cases := []struct {
		name string
		old  []float64
		n    int
		want []float64
	}{
		{"Fenmore's Q damage", f32s(65, 115, 165, 215, 265), 6, f32s(65, 105, 145, 185, 225, 265)},
		{"Fenmore's R damage", f32s(45, 75, 105), 4, f32s(45, 65, 85, 105)},
		{"whole to 1 decimal", f32s(1, 2), 3, f32s(1, 1.5, 2)},
		{"a cooldown to 1 decimal", f32s(10, 9, 8, 7, 6), 6, f32s(10, 9.2, 8.4, 7.6, 6.8, 6)},
		{"whole to 2 decimals", f32s(0, 1), 12, f32s(0, 0.09, 0.18, 0.27, 0.36, 0.45, 0.55, 0.64, 0.73, 0.82, 0.91, 1)},
		{"a flat end stays flat", f32s(2, 3, 4, 5, 5), 6, f32s(2, 2.8, 3.6, 4.4, 5, 5)},
		{"all equal", f32s(60, 60, 60, 60), 6, f32s(60, 60, 60, 60, 60, 60)},
		{"own 2 decimals", f32s(0.15, 0.2, 0.25, 0.3, 0.35), 6, f32s(0.15, 0.19, 0.23, 0.27, 0.31, 0.35)},
		{"own 3 decimals", f32s(0.03, 0.035, 0.04, 0.045, 0.05), 6, f32s(0.03, 0.034, 0.038, 0.042, 0.046, 0.05)},
		{"own 4 decimals", f32s(-0.02, -0.0275, -0.035, -0.0425, -0.05), 6, f32s(-0.02, -0.026, -0.032, -0.038, -0.044, -0.05)},
		{"own 3 decimals kept", f32s(21.875, 37.5, 53.125), 4, f32s(21.875, 32.292, 42.708, 53.125)},
		{"decimals rounded", f32s(1.5, 2.25), 4, f32s(1.5, 1.75, 2, 2.25)},
		{"falling", f32s(11, 9.5, 8, 6.5, 5), 6, f32s(11, 9.8, 8.6, 7.4, 6.2, 5)},
		{"whole falling", f32s(18, 16, 14, 12, 10), 6, f32s(18, 16, 15, 13, 12, 10)},
		{"fewer ranks", f32s(65, 115, 165, 215, 265), 3, f32s(65, 165, 265)},
		{"one rank keeps the last", f32s(65, 115, 165), 1, f32s(165)},
		{"same count", f32s(1, 2, 3), 3, f32s(1, 2, 3)},
		{"one entry", f32s(17.77), 6, f32s(17.77)},
		{"eight", f32s(10, 20, 30, 40, 50), 8, f32s(10, 16, 21, 27, 33, 39, 44, 50)},
	}
	// a count: whole numbers, half away from zero, whatever repeats
	for _, c := range []struct {
		old, want []float64
		n         int
	}{
		{f32s(1, 2), f32s(1, 2, 2), 3},
		{f32s(-1, -2), f32s(-1, -2, -2), 3},
		{f32s(1, 2, 3, 4, 5), f32s(1, 2, 3, 3, 4, 5), 6},
	} {
		if got := ResampleWhole(c.old, c.n); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ResampleWhole(%v, %d) = %v, want %v", c.old, c.n, got, c.want)
		}
		if !WholeRepeats(c.old, c.n) {
			t.Errorf("WholeRepeats(%v, %d) is false", c.old, c.n)
		}
	}
	if WholeRepeats(f32s(65, 115, 165, 215, 265), 6) || WholeRepeats(f32s(0.15, 0.2), 3) || WholeRepeats(f32s(2, 3, 4, 5, 5), 5) {
		t.Error("WholeRepeats on a table that stays whole, a decimal table or the same count")
	}
	for _, c := range cases {
		got := Resample(c.old, c.n)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Resample(%v, %d) = %v, want %v", c.name, c.old, c.n, got, c.want)
		}
		if len(c.old) > 1 && c.n > 1 && (got[0] != c.old[0] || got[len(got)-1] != c.old[len(c.old)-1]) {
			t.Errorf("%s: the first and last entries are not classic's", c.name)
		}
	}
}
