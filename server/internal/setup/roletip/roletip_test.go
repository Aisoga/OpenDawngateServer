package roletip

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/localepatch"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/testgame"
)

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// The keys: FNV-1 of the lower-cased names, as the shipped scripts' keys.
func TestKeys(t *testing.T) {
	want := map[string]uint32{
		Display: 0x4105B103,
		Role:    0x76E89546,
		Slot1:   0x62B74F23,
		Slot2:   0x62B74F20,
		Slot3:   0x62B74F21,

		// gms/core/mods/powerboard.h's kSlotGuids
		PowerDisplay:     0x2CA39B6C,
		PowerCarriers[0]: 0x50F18652,
		PowerCarriers[1]: 0xDD04C070,
		PowerCarriers[2]: 0xDD04C073,
		PowerCarriers[3]: 0xDD04C072,
		PowerCarriers[4]: 0xDD04C075,
		PowerCarriers[5]: 0xDD04C074,
	}
	for name, w := range want {
		if got := Instance(name); got != w {
			t.Errorf("%s: instance %08X, want %08X", name, got, w)
		}
		if got := Instance(strings.ToUpper(name)); got != w {
			t.Errorf("%s: the case counts (%08X)", name, got)
		}
	}
	entries, err := Entries()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(Scripts) {
		t.Fatalf("%d entries for %d scripts", len(entries), len(Scripts))
	}
	for i, e := range entries {
		if e.Type != 0x3681D755 || e.Group != 0xFC0FF8F5 || e.Instance != uint64(want[Scripts[i]]) {
			t.Errorf("%s: key %08X-%08X-%016X", Scripts[i], e.Type, e.Group, e.Instance)
		}
	}
	if fmt.Sprint(Carriers) != fmt.Sprint(Scripts[1:5]) {
		t.Errorf("Carriers %v are not the scripts after the display script %v", Carriers, Scripts)
	}
}

// The package: pinned, the same on every build, and it reads back as the sources.
func TestBuildPackage(t *testing.T) {
	a, err := BuildPackage()
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildPackage()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("two builds differ")
	}
	if got := digest(a); got != PackageSHA256 {
		t.Errorf("%s: SHA-256 %s, pinned %s", PackageFile, got, PackageSHA256)
	}
	entries, err := Entries()
	if err != nil {
		t.Fatal(err)
	}
	if err := dbpf.CheckRoundTrip(a, entries); err != nil {
		t.Fatal(err)
	}
	p, err := dbpf.Parse(a)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range p.Entries {
		data, err := p.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("\r")) {
			t.Errorf("%s: a CR in the stored source", Scripts[i])
		}
		if !bytes.HasPrefix(data, []byte("-- SPDX-License-Identifier: AGPL-3.0-only\n")) {
			t.Errorf("%s: the stored source doesn't start with its licence line", Scripts[i])
		}
	}
}

// Every script parses (checkSyntax, a small Lua 5.1 lexer with block balance; LuaJ's compiler checks them too, in
// re/scripts/bots_lua_check.py) and sets what the tooltip needs.
func TestScripts(t *testing.T) {
	for _, name := range Scripts {
		src, err := Source(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkSyntax(string(src)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		s, err := luac.Load(src) // not a compiled chunk, so luac.LoadSource
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if s.Name != name {
			t.Errorf("%s registers %q", name, s.Name)
		}
		if strings.Count(string(src), "nAbility.RegisterAbility") != 1 {
			t.Errorf("%s: registers more than one ability", name)
		}
		dur, ok := s.Field("duration").(*luac.Table)
		if !ok || dur.Get(1.0) != 0.0 || dur.Get(2.0) != nil {
			t.Errorf("%s: duration %v, want { 0 }", name, s.Field("duration"))
		}
		if v := s.Field("activationType"); v != luac.Global("nActivationType.Unique") {
			t.Errorf("%s: activationType %v", name, v)
		}
		if v := s.Field("deactivationType"); v != 0.0 {
			t.Errorf("%s: deactivationType %v, want 0 (nothing ends it)", name, v)
		}
		for _, f := range []string{"icon", "localizedName", "descriptors"} {
			if v := s.Field(f); v != nil {
				t.Errorf("%s: %s %v: a carrier or the text must have none", name, f, v)
			}
		}
		if name == Display || name == PowerDisplay {
			continue
		}
		most := MaxStackCount
		if strings.HasPrefix(name, PowerDisplay) {
			most = PowerMaxStackCount
		}
		if v := s.Field("maxStackCount"); v != float64(most) {
			t.Errorf("%s: maxStackCount %v, want %d", name, v, most)
		}
		if !strings.Contains(string(src), name+"[ nAbilityFns.Tick ] = function( p )\n  nThread.WaitForever()\nend\n") {
			t.Errorf("%s: its Tick doesn't just wait forever", name)
		}
		if strings.Count(string(src), "nAbilityFns.") != 1 {
			t.Errorf("%s: a carrier has no handler but Tick", name)
		}
	}
	if MaxStackCount >= 1<<24 {
		t.Errorf("maxStackCount %d isn't exact in a 4-byte float", MaxStackCount)
	}
}

// The display script: the HUD table's line, and one token per carrier.
func TestDisplay(t *testing.T) {
	src, err := Source(Display)
	if err != nil {
		t.Fatal(err)
	}
	s, err := luac.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	if v := s.Field("localizedGroup"); v != luac.SPID("HUD") {
		t.Errorf("localizedGroup %v, want the HUD table", v)
	}
	if v := s.Field("localizedDescription"); v != luac.GUID("0x5e70c101") {
		t.Errorf("localizedDescription %v", v)
	}
	if got := localepatch.HUDLines[0x5E70C101]; got != "dgrolevim ~r~ ~a~ ~b~ ~c~" {
		t.Errorf("the HUD line 0x5e70c101 is %q", got)
	}
	for i, f := range []string{"roleMod", "slot1Mod", "slot2Mod", "slot3Mod"} {
		if v := s.Field(f); v != luac.SPID(Carriers[i]) {
			t.Errorf("%s %v, want %s", f, v, Carriers[i])
		}
		tok := "rabc"[i : i+1]
		if !strings.Contains(string(src), `p.token == "`+tok+`" then`+"\n    p.slotMod = self."+f+"\n") {
			t.Errorf("token %s doesn't read %s", tok, f)
		}
	}
}

// The scoreboard's text script: the HUD table's line with a token per player index, and every carrier named once.
func TestPowerDisplay(t *testing.T) {
	src, err := Source(PowerDisplay)
	if err != nil {
		t.Fatal(err)
	}
	s, err := luac.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	if v := s.Field("localizedGroup"); v != luac.SPID("HUD") {
		t.Errorf("localizedGroup %v, want the HUD table", v)
	}
	if v := s.Field("localizedDescription"); v != luac.GUID("0x5e70c10f") {
		t.Errorf("localizedDescription %v", v)
	}
	if got := localepatch.HUDLines[0x5E70C10F]; got != "dgpower ~t~ ~p0~ ~p1~ ~p2~ ~p3~ ~p4~ ~p5~ ~p6~ ~p7~ ~p8~ ~p9~" {
		t.Errorf("the HUD line 0x5e70c10f is %q", got)
	}
	for _, c := range PowerCarriers {
		if n := strings.Count(string(src), `"`+c+`"`); n != 1 {
			t.Errorf("%s is named %d times", c, n)
		}
	}
}

// None of the names is a script of the game's (skipped without the game).
func TestGameHasNoSuchScript(t *testing.T) {
	p, err := dbpf.Parse(testgame.Read(t, "ServerData.package"))
	if err != nil {
		t.Fatal(err)
	}
	ours := map[uint64]string{}
	for _, name := range Scripts {
		ours[uint64(Instance(name))] = name
	}
	for _, e := range p.Entries {
		if name, ok := ours[e.Instance]; ok && e.Type == ScriptType {
			t.Errorf("ServerData.package already holds %s's key (group %08X)", name, e.Group)
		}
	}
}

func TestCheckSyntax(t *testing.T) {
	for _, c := range []struct {
		src string
		ok  bool
	}{
		{"x = 1\n", true},
		{"f = function( p )\n  if a then b() elseif c then d() else e() end\nend\n", true},
		{"for i = 1, 3 do x = { i, [2] = 'a' } end\nwhile y do y = nil end\nrepeat z = 1 until z\n", true},
		{"s = \"a \\\" -- not a comment\" -- a comment ( [\n", true},
		{"f = function( p )\n  if a then b() end\n", false}, // an open function
		{"if a then end end\n", false},                      // one end too many
		{"x = ( 1\n", false},                                // an open bracket
		{"x = { 1 )\n", false},                              // the wrong bracket
		{"s = \"open\n", false},                             // an open string
		{"--[[ a long comment ]]\n", false},                 // long forms aren't used by our scripts
		{"x = 1 @ 2\n", false},                              // not a Lua character
		{"repeat x = 1 end\n", false},                       // repeat ends with until
	} {
		if err := checkSyntax(c.src); (err == nil) != c.ok {
			t.Errorf("checkSyntax(%q) = %v, want ok %v", c.src, err, c.ok)
		}
	}
}

// checkSyntax is a small check of Lua 5.1 source: the tokens (names, numbers, short strings, line comments and the
// operators) and the balance of blocks (function, if, do, repeat … until; while and for open their do) and brackets.
// Long strings and comments are refused (our scripts don't use them).
func checkSyntax(src string) error {
	var stack []string
	line := 1
	push := func(s string) { stack = append(stack, s) }
	pop := func(close, want string) error {
		if len(stack) == 0 || stack[len(stack)-1] != want {
			return fmt.Errorf("line %d: %q closes nothing open", line, close)
		}
		stack = stack[:len(stack)-1]
		return nil
	}
	isName := func(c byte) bool {
		return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t':
			i++
		case strings.HasPrefix(src[i:], "--"):
			if strings.HasPrefix(src[i:], "--[") {
				return fmt.Errorf("line %d: a long comment", line)
			}
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '"' || c == '\'':
			j := i + 1
			for ; j < len(src) && src[j] != c; j++ {
				if src[j] == '\n' {
					return fmt.Errorf("line %d: an open string", line)
				}
				if src[j] == '\\' {
					j++
				}
			}
			if j >= len(src) {
				return fmt.Errorf("line %d: an open string", line)
			}
			i = j + 1
		case isName(c):
			j := i
			for j < len(src) && (isName(src[j]) || (c >= '0' && c <= '9' && src[j] == '.')) {
				j++
			}
			switch w := src[i:j]; w {
			case "function", "if", "do":
				push("end")
			case "repeat":
				push("until")
			case "end", "until":
				if err := pop(w, w); err != nil {
					return err
				}
			}
			i = j
		case c == '(' || c == '{':
			push(map[byte]string{'(': ")", '{': "}"}[c])
			i++
		case c == '[':
			if i+1 < len(src) && (src[i+1] == '[' || src[i+1] == '=') {
				return fmt.Errorf("line %d: a long string", line)
			}
			push("]")
			i++
		case c == ')' || c == '}' || c == ']':
			if err := pop(string(c), string(c)); err != nil {
				return err
			}
			i++
		case strings.IndexByte("=~<>+-*/%^#.,;:", c) >= 0:
			i++
		default:
			return fmt.Errorf("line %d: %q isn't Lua", line, c)
		}
	}
	if len(stack) > 0 {
		return fmt.Errorf("at the end: %q still open", stack[len(stack)-1])
	}
	return nil
}
