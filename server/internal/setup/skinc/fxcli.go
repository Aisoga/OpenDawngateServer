package skinc

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// runEffects prints a shaper's effect inventory (SKINFX): with --json the whole skins.FxInventory, else a summary
// per event (its ability, its effects and what each draws).
func runEffects(g *Game, o opts, stdout io.Writer, emit func(any)) int {
	sh, ok := g.Shaper(o.args[0])
	if !ok {
		fmt.Fprintf(stdout, "skinc: no shaper %q (skinc shapers lists them)\n", o.args[0])
		return 2
	}
	inv, err := g.Inventory(sh, true)
	if err != nil {
		fmt.Fprintf(stdout, "skinc: %v\n", err)
		return 2
	}
	if o.json {
		emit(inv)
		return 0
	}
	fmt.Fprintf(stdout, "%s (%s): %d skinned events, %d effects, %d textures, %d models\n", sh.Title, sh.Key,
		len(inv.Events), len(inv.Effects), len(inv.Textures), len(inv.Models))
	if inv.Refused != "" {
		fmt.Fprintf(stdout, "recolour refused: %s\n", inv.Refused)
	}
	for _, a := range inv.Abilities {
		fmt.Fprintf(stdout, "ability %-9s %s\n", a.ID, a.Script)
	}
	byName := map[string]int{}
	for i, e := range inv.Effects {
		byName[strings.ToLower(e.Name)] = i
	}
	for _, ev := range inv.Events {
		ab := ev.Ability
		if ab == "" {
			ab = "-"
		} else if ev.AbilityBy == "name" {
			ab += " (by name)"
		}
		fmt.Fprintf(stdout, "%s [%s]\n", ev.Event, ab)
		for _, e := range ev.Effects {
			note := ""
			switch {
			case !e.Drawn:
				note = " (no effect directory has it: kept)"
			case len(e.Viewer) > 0:
				note = " (per viewer: " + strings.Join(e.Viewer, ", ") + "; kept)"
			}
			fmt.Fprintf(stdout, "  %s%s\n", e.Name, note)
			if i, ok := byName[strings.ToLower(e.Name)]; ok && e.Drawn {
				info := inv.Effects[i]
				var parts []string
				for k, n := range info.Components {
					parts = append(parts, fmt.Sprintf("%s %d", k, n))
				}
				sort.Strings(parts)
				fmt.Fprintf(stdout, "    %s; %d textures, %d models\n", strings.Join(parts, ", "), len(info.Textures), len(info.Models))
			}
		}
	}
	return 0
}
