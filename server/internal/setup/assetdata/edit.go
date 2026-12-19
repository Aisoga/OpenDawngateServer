package assetdata

import (
	"fmt"
	"math"
	"strings"
)

// Helpers for compilers that copy a parsed asset and change some of its numbers (mapc's map-owned tuning, modc's
// variant records). Moved here from mapc by MOD2 without a change of behaviour.

// Clone is a deep copy of a parsed value: objects and lists are copied, everything else is shared (immutable).
func Clone(v any) any {
	switch x := v.(type) {
	case *Object:
		o := NewObject()
		for _, k := range x.Keys() {
			e, _ := x.Get(k)
			o.Set(k, Clone(e))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = Clone(e)
		}
		return out
	}
	return v
}

// CloneObject is a deep copy of a parsed object.
func CloneObject(o *Object) *Object { return Clone(o).(*Object) }

// Num is a parsed number as a float64 (float32, float64, int64, uint64); anything else is 0.
func Num(v any) float64 {
	switch x := v.(type) {
	case float32:
		return float64(x)
	case float64:
		return x
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	}
	return 0
}

// SetNum sets a scalar member to v in its type's Go value (float32, int64, uint64, bool; ParseExact's): a float
// member as float32, a bool as v != 0, an integer rounded.
func SetNum(t *Type, o *Object, k string, v float64) error {
	typ := ""
	for _, m := range t.Members {
		if m.Name == k {
			typ = m.Type
		}
	}
	switch {
	case typ == "float":
		o.Set(k, float32(v))
	case typ == "bool":
		o.Set(k, v != 0)
	case strings.HasPrefix(typ, "uint"):
		o.Set(k, uint64(math.Round(v)))
	case strings.HasPrefix(typ, "int"):
		o.Set(k, int64(math.Round(v)))
	default:
		return fmt.Errorf("%s.%s: no number member (%q)", t.Name, k, typ)
	}
	return nil
}
