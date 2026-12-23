package modc

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// The ability scripts' report (MOD3, R6): `modc report <mod folder> --copy <game copy> [--json]` prints what the
// build does to every number table of the scripts a shaper reaches: per shaper and script the tables that change
// (old entries, new entries, the rule, the slot), the tables the rule leaves undecided with the reason, the
// findings and the totals. The game copy is the folder that holds game\Data.

// ReportUsage is the report command's usage line.
const ReportUsage = "usage:\n" + reportLine

// reportLine is the report command's line of the usage texts (ReportUsage, Usage).
const reportLine = `  modc report   [--json] <mod folder> --copy <game copy>   what the mod does to the ability scripts' numbers`

// RunReport is the report command: args after "report"; the exit code (0, 1: the mod fails its checks or the
// build fails or finds an error, 2: usage).
func RunReport(args []string, stdout, stderr io.Writer) int {
	asJSON, copyDir := false, ""
	var pos []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--json":
			asJSON = true
		case a == "--copy" && i+1 < len(args):
			copyDir = args[i+1]
			i++
		case len(a) > 1 && a[0] == '-':
			fmt.Fprintf(stderr, "modc: unknown option %s\n%s\n", a, ReportUsage)
			return 2
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 1 || copyDir == "" {
		fmt.Fprintln(stderr, ReportUsage)
		return 2
	}
	r, m := Check(pos[0])
	if !r.OK {
		for _, f := range r.Findings {
			if f.Severity == Error {
				fmt.Fprintln(stderr, f)
			}
		}
		fmt.Fprintf(stderr, "mod %s: %d error(s): no report\n", r.Mod, r.Errors())
		return 1
	}
	g, err := OpenGameScripts(copyDir)
	if err != nil {
		fmt.Fprintf(stderr, "modc: %s: %v\n", copyDir, err)
		return 1
	}
	b, err := g.Build(m)
	if err != nil {
		fmt.Fprintf(stderr, "modc: mod %s: %v\n", m.ID, err)
		return 1
	}
	if asJSON {
		out, _ := json.MarshalIndent(b, "", "  ")
		fmt.Fprintln(stdout, string(out))
	} else {
		WriteReport(stdout, b)
	}
	if n := Errors(b.Findings); n > 0 {
		fmt.Fprintf(stderr, "mod %s: %d error(s): the mod isn't built\n", m.ID, n)
		return 1
	}
	return 0
}

// nums writes a table's entries as the float32 values a chunk holds: 65/105/145.
func nums(v []float64) string {
	s := make([]string, len(v))
	for i, x := range v {
		s[i] = strconv.FormatFloat(float64(float32(x)), 'g', -1, 32)
	}
	return strings.Join(s, "/")
}

// groupOf names the shapers that reach a script: one shaper's name, or "Shared by N shapers: ...".
func groupOf(shapers []string) string {
	switch len(shapers) {
	case 0:
		return "No shaper"
	case 1:
		return shapers[0]
	}
	return fmt.Sprintf("Shared by %d shapers: %s", len(shapers), strings.Join(shapers, ", "))
}

// sortedGroups orders groups: single shapers by name, then the shared ones.
func sortedGroups(groups map[string]bool) []string {
	out := keys(groups)
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := strings.HasPrefix(out[i], "Shared by"), strings.HasPrefix(out[j], "Shared by")
		if si != sj {
			return !si
		}
		return out[i] < out[j]
	})
	return out
}

// WriteReport writes the report's text.
func WriteReport(w io.Writer, b *ScriptBuild) {
	fmt.Fprintf(w, "Mod %s: Q/W/E %d -> %d ranks, the ultimate %d -> %d", b.Mod, classicQWERanks, b.AbilityRanks,
		classicUltRanks, b.UltimateRanks)
	if b.Resample == "" {
		fmt.Fprintln(w, "; no abilities block: no script variant")
	} else {
		fmt.Fprintf(w, "; resample %s; package %s (%d variants)\n", b.Resample, b.PackageName, len(b.Variants))
	}
	variant := map[string]Variant{}
	for _, v := range b.Variants {
		variant[v.Base] = v
	}
	groups := map[string]bool{}
	byGroup := map[string][]Decision{}
	for _, d := range b.Tables {
		if d.Rule == RuleUndecided {
			continue
		}
		k := groupOf(d.Shapers)
		groups[k] = true
		byGroup[k] = append(byGroup[k], d)
	}
	for _, k := range sortedGroups(groups) {
		fmt.Fprintf(w, "\n%s\n", k)
		last := ""
		for _, d := range byGroup[k] {
			if d.Script != last {
				last = d.Script
				v := variant[d.Script]
				name := "(no variant)"
				if v.Name != "" {
					name = "-> " + v.Name
				}
				fmt.Fprintf(w, "  %s %s\n", d.Script, name)
			}
			fmt.Fprintf(w, "    %s %s", d.Table, nums(d.Old))
			if d.New != nil {
				fmt.Fprintf(w, " -> %s", nums(d.New))
			}
			fmt.Fprintf(w, "  %s", d.Rule)
			if d.Slot != "" {
				fmt.Fprintf(w, " (%s", d.Slot)
				if d.By != "" {
					fmt.Fprintf(w, ", by the rank of %s", d.By)
				}
				fmt.Fprint(w, ")")
			}
			if d.Rounding != "" {
				fmt.Fprintf(w, " %s", d.Rounding)
			}
			if d.Linear != nil {
				fmt.Fprintf(w, " (linear: %s)", nums(d.Linear))
			}
			if d.Rule == RuleKept && d.Reason != "" {
				fmt.Fprintf(w, " (undecided: %s)", d.Reason)
			}
			fmt.Fprintln(w)
		}
	}
	writeNumbers(w, b, variant)
	var referring []string
	for _, v := range b.Variants {
		if len(v.Changed)+len(v.Numbers) == 0 {
			referring = append(referring, fmt.Sprintf("%s (names %s)", v.Base, strings.Join(v.Renamed, ", ")))
		}
	}
	if len(referring) > 0 {
		fmt.Fprintf(w, "\nVariants that only name other variants (%d):\n", len(referring))
		for _, s := range referring {
			fmt.Fprintf(w, "  %s\n", s)
		}
	}
	WriteUndecided(w, b)
	if len(b.Findings) > 0 {
		fmt.Fprintf(w, "\nFindings (%d):\n", len(b.Findings))
		for _, f := range b.Findings {
			fmt.Fprintf(w, "  %s\n", f)
		}
	}
	t := b.Totals
	var by []string
	for _, k := range keysInt(t.UndecidedBy) {
		by = append(by, fmt.Sprintf("%s %d", k, t.UndecidedBy[k]))
	}
	undecided := strconv.Itoa(t.Undecided) + " undecided"
	if len(by) > 0 {
		undecided += " (" + strings.Join(by, ", ") + ")"
	}
	numbers := ""
	if t.NumbersSet > 0 {
		numbers = fmt.Sprintf("single numbers: %d set; ", t.NumbersSet)
	}
	fmt.Fprintf(w, "\nTotals: %d scripts with variants (%d with changed tables, %d naming variants) of %d scripts the "+
		"shapers reach; tables: %d resampled (%d whole-number tables with decimals, %d count tables kept whole), %d set by an exception, %d kept by an exception, %s, "+
		"%d per-rank unchanged, %d level-scaled, %d one-entry; exceptions: %d applied, %d unused, %d unknown; %s"+
		"%d references from outside, %d untraced reads\n", t.Variants, t.VariantsChanged, t.VariantsReferring,
		t.ScriptsInScope, t.Resampled, t.Decimals, t.WholeCounts, t.SetByException, t.Kept, undecided, t.Unchanged, t.Untouched, t.OneEntry,
		t.ExceptionsApplied, t.ExceptionsUnused, t.ExceptionsUnknown, numbers, t.OutsideReferences, t.UntracedReads)
}

// writeNumbers writes the single numbers the mod sets, by shaper and script: old -> new, the range and what it does.
func writeNumbers(w io.Writer, b *ScriptBuild, variant map[string]Variant) {
	if len(b.Numbers) == 0 {
		return
	}
	fmt.Fprintf(w, "\nSingle numbers set by the mod (%d):\n", len(b.Numbers))
	groups, byGroup := map[string]bool{}, map[string][]NumberSet{}
	for _, x := range b.Numbers {
		k := groupOf(x.Shapers)
		groups[k] = true
		byGroup[k] = append(byGroup[k], x)
	}
	for _, k := range sortedGroups(groups) {
		fmt.Fprintf(w, "%s\n", k)
		last := ""
		for _, x := range byGroup[k] {
			if x.Script != last {
				last = x.Script
				name := "(no variant)"
				if v := variant[x.Script]; v.Name != "" {
					name = "-> " + v.Name
				}
				fmt.Fprintf(w, "  %s %s\n", x.Script, name)
			}
			fmt.Fprintf(w, "    %s %s -> %s  (%s to %s; %s: %s)\n", x.Name, numberText(x.Old), numberText(x.New),
				numberText(x.Min), numberText(x.Max), x.Kind, strings.Join(x.Does, "; "))
		}
	}
}

// WriteUndecided writes the undecided tables by shaper and script, each with the exception that would settle it
// by keeping classic's entries (replace "keep": true by "values": [...] to set them).
func WriteUndecided(w io.Writer, b *ScriptBuild) {
	groups := map[string]bool{}
	byGroup := map[string][]Decision{}
	n := 0
	for _, d := range b.Tables {
		if d.Rule != RuleUndecided {
			continue
		}
		n++
		k := groupOf(d.Shapers)
		groups[k] = true
		byGroup[k] = append(byGroup[k], d)
	}
	if n == 0 {
		fmt.Fprintln(w, "\nUndecided: none")
		return
	}
	fmt.Fprintf(w, "\nUndecided (%d tables, left as classic's; each line under a table is the exception that keeps it, "+
		"replace \"keep\": true by \"values\": [...] to set it):\n", n)
	for _, k := range sortedGroups(groups) {
		fmt.Fprintf(w, "%s\n", k)
		last := ""
		for _, d := range byGroup[k] {
			if d.Script != last {
				last = d.Script
				fmt.Fprintf(w, "  %s\n", d.Script)
			}
			slot := ""
			if d.Slot != "" {
				slot = d.Slot + "; "
			}
			fmt.Fprintf(w, "    %s %s (%s%s: %s)\n", d.Table, nums(d.Old), slot, d.Kind, d.Reason)
			fmt.Fprintf(w, "      {\"script\": %q, \"table\": %q, \"keep\": true}\n", d.Script, d.Table)
		}
	}
}

func keysInt(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
