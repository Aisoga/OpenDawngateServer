package modc

import "math"

// maxResampleDecimals is the finest precision the rule rounds to (mods/README.md says the rule).
const maxResampleDecimals = 4

// Resample is the abilities block's "linear" rule (the first mod's flattening): new rank k of n takes
// the classic table at position (k-1)/(n-1) of its length, linear between the two neighbouring entries, so the first
// and last entries are classic's exactly. The entries between are rounded (half away from zero) to the coarsest
// precision, from the classic table's own (whole numbers for a whole-number table) to 4 decimals, at which every
// two neighbouring ranks that the exact resampling makes different stay different: 10/9/8/7/6 gives 10/9.2/8.4/
// 7.6/6.8/6, 65/115/165/215/265 stays whole. Each entry is compared and stored as the float32 a chunk holds. A
// one-entry table, or n equal to the table's length, comes back unchanged; n of 1 keeps only the last entry (the
// classic maximum).
func Resample(old []float64, n int) []float64 {
	out, _ := resampleRounded(old, n, -1)
	return out
}

// ResampleWhole is Resample rounded to whole numbers whatever repeats (a table that counts things,
// countFields).
func ResampleWhole(old []float64, n int) []float64 {
	out, _ := resampleRounded(old, n, 0)
	return out
}

// WholeRepeats tells whether a whole-number table resampled to n ranks at whole numbers repeats a neighbour the
// exact resampling keeps apart (so the rule gives it decimals).
func WholeRepeats(old []float64, n int) bool {
	if !isWhole(old) || len(old) <= 1 || n == len(old) || n <= 1 {
		return false
	}
	_, ok := resampleRounded(old, n, 0)
	return !ok
}

func isWhole(v []float64) bool {
	for _, x := range v {
		if x != math.Trunc(x) {
			return false
		}
	}
	return true
}

// ownDecimals is the number of decimals the table's entries need as float32s (0 for whole numbers); above
// maxResampleDecimals it gives maxResampleDecimals+1 (the entries between then keep the exact float32).
func ownDecimals(v []float64) int {
	for d := 0; d <= maxResampleDecimals; d++ {
		ok := true
		for _, x := range v {
			if float32(roundTo(x, d)) != float32(x) {
				ok = false
				break
			}
		}
		if ok {
			return d
		}
	}
	return maxResampleDecimals + 1
}

func roundTo(x float64, d int) float64 {
	p := math.Pow(10, float64(d))
	return math.Round(x*p) / p
}

// resampleRounded resamples at the precision decimals (>= 0) or, for -1, at the rule's coarsest that keeps the
// exact resampling's different neighbours different; ok tells whether the result does.
func resampleRounded(old []float64, n, decimals int) (out []float64, ok bool) {
	if len(old) <= 1 || n == len(old) || n < 1 {
		return append([]float64(nil), old...), true
	}
	if n == 1 {
		return []float64{old[len(old)-1]}, true
	}
	exact := make([]float64, n)
	last := len(old) - 1
	for k := range n {
		switch k {
		case 0:
			exact[k] = old[0]
		case n - 1:
			exact[k] = old[last]
		default:
			pos := float64(k) * float64(last) / float64(n-1)
			i := int(math.Floor(pos))
			if i >= last {
				i = last - 1
			}
			exact[k] = old[i] + (pos-float64(i))*(old[i+1]-old[i])
		}
	}
	at := func(d int) ([]float64, bool) {
		r := make([]float64, n)
		for k, v := range exact {
			if k != 0 && k != n-1 && d <= maxResampleDecimals {
				v = roundTo(v, d)
			}
			r[k] = float64(float32(v))
		}
		for k := 1; k < n; k++ {
			if r[k] == r[k-1] && float32(exact[k]) != float32(exact[k-1]) {
				return r, false
			}
		}
		return r, true
	}
	if decimals >= 0 {
		return at(decimals)
	}
	from := ownDecimals(old)
	for d := from; d <= maxResampleDecimals; d++ {
		if r, ok := at(d); ok {
			return r, true
		}
	}
	return at(max(from, maxResampleDecimals+1))
}
