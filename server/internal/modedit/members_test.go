package modedit

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"dawngate/server/internal/setup/modc"
)

// TestMembers holds the list of the page's members self-test (modedit/web/selftest/members.js, PATHS) against the format
// itself: a member of mod.json that the list lacks has no screen that shows it, and is named here. The page has a public
// repository of its own, so a checkout of the server alone has nothing to check.
func TestMembers(t *testing.T) {
	js, err := os.ReadFile("../../../modedit/web/selftest/members.js")
	if os.IsNotExist(err) {
		t.Skip("the mod editor's page isn't in this checkout")
	}
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("PATHS = `([^`]+)`").FindSubmatch(js)
	if m == nil {
		t.Fatal("no PATHS in members.js")
	}
	shown := strings.Fields(string(m[1]))
	var have []string
	members(reflect.TypeOf(modc.Mod{}), "", &have)
	if len(have) < 60 {
		t.Fatalf("only %d members found in the format", len(have))
	}
	for _, p := range have {
		if !slices.Contains(shown, p) {
			t.Errorf("no screen of the page shows %s", p)
		}
	}
	for _, p := range shown {
		if !slices.Contains(have, p) {
			t.Errorf("the page's list names %s, which the format hasn't", p)
		}
	}
}

func members(t reflect.Type, path string, out *[]string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case t == reflect.TypeOf(modc.MapSet{}) || t == reflect.TypeOf(modc.Selector{}): // written as one word or a list
	case t.Kind() == reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if f.Anonymous && name == "" {
				members(f.Type, path, out)
				continue
			}
			if name == "-" || !f.IsExported() {
				continue
			}
			if name == "" {
				name = f.Name
			}
			members(f.Type, strings.TrimPrefix(path+"."+name, "."), out)
		}
		return
	case t.Kind() == reflect.Map:
		members(t.Elem(), path+".*", out)
		return
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Struct:
		members(t.Elem(), path+"[]", out)
		return
	}
	*out = append(*out, path)
}
