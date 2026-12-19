package modc

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// emittedRuleIDs reads this package's sources (not its tests) and returns every rule id a finding can carry: the
// first argument of each errorf/warnf call and of each add(rule, Error|Warning, …), and the Rule of each Finding
// literal, resolved through the package's string constants. A rule argument that is neither such a constant, the
// helpers' own parameter rule, nor the rules block's pass-through of mapc's findings (f.Rule in rules()) fails the
// test, so a new kind of emission can't slip past it. mapc is true when the pass-through was seen.
func emittedRuleIDs(t *testing.T) (ids map[string][]string, mapc bool) {
	t.Helper()
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	consts := map[string]string{}
	var parsed []*ast.File
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, f)
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if i < len(vs.Values) {
						if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							v, _ := strconv.Unquote(lit.Value)
							consts[n.Name] = v
						}
					}
				}
			}
		}
	}
	ids = map[string][]string{}
	for _, f := range parsed {
		var fn string
		take := func(e ast.Expr) {
			at := fset.Position(e.Pos()).String()
			switch x := e.(type) {
			case *ast.Ident:
				if v, ok := consts[x.Name]; ok {
					ids[v] = append(ids[v], at)
					return
				}
				if x.Name == "rule" && (fn == "add" || fn == "errorf" || fn == "warnf" || fn == "levelling" ||
					fn == "HostLevellingCheck") {
					return // the helpers themselves: their callers are checked; levelling's is HostLevellingCheck's
				}
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && id.Name == "f" && x.Sel.Name == "Rule" && fn == "rules" {
					mapc = true
					return
				}
				if id, ok := x.X.(*ast.Ident); ok && id.Name == "f" && x.Sel.Name == "rule" && fn == "failedBuild" {
					return // a content fault's rule: the fault(rule, …) calls are checked (MODFIX2)
				}
			}
			t.Errorf("%s: a finding's rule id the test can't resolve (in %s)", at, fn)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				fn = x.Name.Name
			case *ast.ReturnStmt: // MODFIX2 R10: the host check's rule ids (levelling's errorf passes them on)
				if fn == "HostLevellingCheck" && len(x.Results) == 2 {
					if lit, ok := x.Results[0].(*ast.BasicLit); !ok || lit.Value != `""` {
						take(x.Results[0])
					}
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "fault" && len(x.Args) == 2 {
					take(x.Args[0]) // a content fault: its rule becomes the finding's (MODFIX2)
					break
				}
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok || len(x.Args) == 0 {
					break
				}
				switch sel.Sel.Name {
				case "errorf", "warnf":
					take(x.Args[0])
				case "add":
					if len(x.Args) >= 4 {
						if sev, ok := x.Args[1].(*ast.Ident); ok && (sev.Name == "Error" || sev.Name == "Warning") {
							take(x.Args[0])
						}
					}
				}
			case *ast.CompositeLit:
				if id, ok := x.Type.(*ast.Ident); !ok || id.Name != "Finding" || len(x.Elts) == 0 {
					break
				}
				for i, el := range x.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Rule" {
							take(kv.Value)
						}
					} else if i == 0 {
						take(el)
					}
				}
			}
			return true
		})
	}
	return ids, mapc
}

// TestRuleTableCoversFindings (MODFIX R1): the table modc rules prints (Rules, RulesIDs, BuildRules) holds every id a
// finding of this package can carry, read from the sources, and no row that no finding carries; the rules block's ids
// are mapc's own; modc rules (text and --json) lists every row.
func TestRuleTableCoversFindings(t *testing.T) {
	emitted, viaMapc := emittedRuleIDs(t)
	if len(emitted) < 30 || !viaMapc {
		t.Fatalf("the sources gave %d ids (mapc's pass-through %v): the reader misses the emissions", len(emitted), viaMapc)
	}
	table := map[string]bool{}
	for _, r := range append(append([]Rule(nil), Rules...), BuildRules...) {
		if table[r.ID] {
			t.Errorf("%s is twice in the table", r.ID)
		}
		table[r.ID] = true
	}
	for id, at := range emitted {
		if !table[id] {
			t.Errorf("the finding %s (%s) isn't in modc rules' table", id, strings.Join(at, ", "))
		}
	}
	for id := range table {
		if _, ok := emitted[id]; !ok {
			t.Errorf("the table's %s is no finding's id", id)
		}
	}

	// the rules block's ids: mapc's checks emit exactly RulesIDs
	src, err := os.ReadFile(filepath.Join("..", "mapc", "rules.go"))
	if err != nil {
		t.Fatal(err)
	}
	var fromMapc []string
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`"(rules\.[a-z-]+)"`).FindAllSubmatch(src, -1) {
		if id := string(m[1]); !seen[id] {
			seen[id] = true
			fromMapc = append(fromMapc, id)
		}
	}
	want := append([]string(nil), RulesIDs...)
	sort.Strings(fromMapc)
	sort.Strings(want)
	if strings.Join(fromMapc, " ") != strings.Join(want, " ") {
		t.Errorf("mapc's rules ids %v, RulesIDs %v", fromMapc, want)
	}

	var out, errb bytes.Buffer
	if c := Run([]string{"rules"}, &out, &errb); c != 0 {
		t.Fatalf("modc rules: %d %s", c, errb.String())
	}
	n := 0
	for id := range table {
		if strings.Contains(out.String(), "\n"+id+" ") || strings.HasPrefix(out.String(), id+" ") {
			n++
		} else {
			t.Errorf("modc rules doesn't list %s", id)
		}
	}
	if !strings.Contains(out.String(), "rules.*") {
		t.Error("modc rules doesn't name the rules block's ids")
	}
	t.Logf("modc rules lists %d ids (%d of the check, %d of the build) and rules.*", n, len(Rules), len(BuildRules))
	out.Reset()
	if c := Run([]string{"rules", "--json"}, &out, &errb); c != 0 {
		t.Fatalf("modc rules --json: %d", c)
	}
	for id := range table {
		if !strings.Contains(out.String(), strconv.Quote(id)) {
			t.Errorf("modc rules --json doesn't list %s", id)
		}
	}
}

// TestUsageNamesEveryCommand (MODFIX R2): modc's usage text names each command tools/modc runs, report included.
func TestUsageNamesEveryCommand(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "tools", "modc", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(src, []byte(`args[0] == "report"`)) {
		t.Fatal("tools/modc no longer runs report itself: check this test")
	}
	for _, cmd := range []string{"check", "describe", "rules", "report"} {
		if !strings.Contains(Usage, "\n  modc "+cmd+" ") {
			t.Errorf("the usage text lacks %s:\n%s", cmd, Usage)
		}
	}
	if !strings.Contains(ReportUsage, "modc report") {
		t.Errorf("the report's usage: %s", ReportUsage)
	}
	var out, errb bytes.Buffer
	if c := Run(nil, &out, &errb); c != 2 || !strings.Contains(errb.String(), "modc report   [--json] <mod folder> --copy <game copy>") {
		t.Errorf("modc without a command: %d %q", c, errb.String())
	}
}
