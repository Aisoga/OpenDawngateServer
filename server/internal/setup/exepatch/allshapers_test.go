package exepatch

import (
	"bytes"
	"strings"
	"testing"
)

const allShapersSummary = "; the Profile's Career keeps every shaper with games, not the five most played"

func TestAllShapersSynthetic(t *testing.T) {
	orig := SyntheticExe()
	on, summary, err := Patch(orig, modB, Options{NoQuietBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	off, offSummary, err := Patch(orig, modB, Options{NoAllShapers: true, NoQuietBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary != offSummary+allShapersSummary {
		t.Errorf("summary %q", summary)
	}
	// on and off differ in two bytes, the compares' numbers
	var want [][2]int
	for _, s := range allShapersSites {
		want = append(want, [2]int{synthOffset(s.va) + 2, synthOffset(s.va) + 3})
	}
	got := diffRanges(off, on)
	if len(got) != len(want) {
		t.Fatalf("changes %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] || off[want[i][0]] != 5 || on[want[i][0]] != 127 {
			t.Errorf("change %v, want %v (%d -> %d)", got[i], want[i], off[want[i][0]], on[want[i][0]])
		}
	}
	for i, s := range allShapersSites {
		half := bytes.Clone(on)
		copy(half[synthOffset(s.va):], s.orig)
		for _, c := range []struct {
			b    []byte
			want string
		}{{orig, "as-shipped"}, {off, "as-shipped"}, {on, "on"}, {half, "unknown"}} {
			if d, err := Describe(c.b); err != nil || d["allshapers"] != c.want {
				t.Errorf("site %d: describe %q, want %q (%v)", i, d["allshapers"], c.want, err)
			}
		}
		wrong := bytes.Clone(orig)
		wrong[synthOffset(s.va)] = 0xCC
		if _, _, err := Patch(wrong, modB, Options{NoAllShapers: true}); err == nil ||
			!strings.Contains(err.Error(), "the Profile's five most played shapers") {
			t.Errorf("site %d, a wrong build: %v", i, err)
		}
	}
}

// On the real exe, what the patch relies on: both compares count the same list (from its head at manager +0x6C), the
// first only when the new row would come last, and what each jump skips.
func TestAllShapersOnTheGame(t *testing.T) {
	orig := gameExe(t)
	img, err := parsePE(orig)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		va   uint32
		want string
		what string
	}{
		{0x00AA5D5C, "83c66c", "add esi, 0x6c: the list of shapers"},
		{0x00AA5D70, "3b5f0c7708", "cmp ebx, [edi+0xc]; ja: the first row with fewer games"},
		{0x00AA5D7D, "3bfe7512", "cmp edi, esi; jnz 0x00AA5D93: not the last place, insert"},
		{0x00AA5D81, "33c93bc6740c8b00413bc675f9", "the rows counted into ecx"},
		{0x00AA5D8E, "83f905736e", "cmp ecx, 5; jae 0x00AA5E01 (the next key)"},
		{0x00AA5DD0, "33c93bc6742b8b00413bc675f9", "the rows counted again after the insert"},
		{0x00AA5DDD, "83f905761f", "cmp ecx, 5; jbe 0x00AA5E01 (the next key)"},
		{0x00AA5DE2, "8b4424148b40708b4804", "else the last row (manager +0x70) goes"},
	} {
		o, err := img.offset(c.va, len(c.want)/2)
		if err != nil {
			t.Fatal(err)
		}
		if b := orig[o : o+len(c.want)/2]; !bytes.Equal(b, mustHex(c.want)) {
			t.Errorf("%#x: % x, want %s (%s)", c.va, b, c.want, c.what)
		}
	}
}
