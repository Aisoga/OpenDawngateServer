package mapc

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestHostMapRecords: the match host asks for the records of a mod's own maps by name (gms/core/mods/records.h
// MapRecordsOf). Its two lists are the compiler's: what every map has, and what only some have.
func TestHostMapRecords(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	src, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "gms", "core", "mods", "records.h"))
	if err != nil {
		t.Fatal(err)
	}
	list := func(name string) []string {
		m := regexp.MustCompile(`(?s)` + name + `\[\] = \{(.*?)\};`).FindSubmatch(src)
		if m == nil {
			t.Fatalf("records.h has no %s", name)
		}
		var out []string
		for _, s := range regexp.MustCompile(`"([^"]*)"`).FindAllSubmatch(m[1], -1) {
			out = append(out, string(s[1]))
		}
		slices.Sort(out)
		return out
	}
	var always []string
	for _, n := range AssetNames("CM_Own") {
		always = append(always, strings.TrimPrefix(n, "CM_Own"))
	}
	optional := []string{"_" + setProps + ".Markerset"}
	for _, k := range TuningKinds {
		optional = append(optional, TuningAsset("", k.Class))
	}
	slices.Sort(always)
	slices.Sort(optional)
	if got := list("kAlways"); !slices.Equal(got, always) {
		t.Errorf("kAlways: the host has %v, the compiler makes %v", got, always)
	}
	if got := list("kOptional"); !slices.Equal(got, optional) {
		t.Errorf("kOptional: the host has %v, the compiler makes %v", got, optional)
	}
}
