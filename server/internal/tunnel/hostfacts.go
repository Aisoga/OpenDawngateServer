package tunnel

import (
	"encoding/base64"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The match host servers a server has, as the info hello's facts (the launcher shows them beside the server): one
// fact a region, FactHosts + the region's alias ("hosts.eu") → the number of its host machines that are there now,
// a dot, and the region's display name in base64url without padding ("1.RXVyb3Bl": a fact's value holds only
// letters, digits and . _ + -, and a name may have blanks and brackets). A region whose machines are all away has 0.
// A server of a release before these facts, or one without match hosts, names none.

// FactHosts is the key prefix of the facts naming a region's host machines: FactHosts + alias.
const FactHosts = "hosts."

// MaxHostFacts is the most regions a server names (the facts of an info reply are bounded: maxFacts).
const MaxHostFacts = 8

// maxHostName is the longest display name a fact carries, in bytes (a fact's value is at most 64 characters).
const maxHostName = 40

// HostRegion is one region of a server's match hosts.
type HostRegion struct {
	Alias    string `json:"alias"`
	Name     string `json:"name"`
	Machines int    `json:"machines"`
}

// HostFacts are the facts for the regions (at most MaxHostFacts, in their order): what dgserver adds to its info
// hello's facts. A region whose alias isn't a fact key's (empty, or other characters than a-z 0-9 _ -) is left out.
func HostFacts(regions []HostRegion) map[string]string {
	facts := map[string]string{}
	for _, r := range regions {
		alias := strings.ToLower(strings.TrimSpace(r.Alias))
		if len(facts) >= MaxHostFacts || !hostAlias(alias) {
			continue
		}
		name := r.Name
		for len(name) > maxHostName { // cut at a character's end
			_, size := utf8.DecodeLastRuneInString(name)
			name = name[:len(name)-size]
		}
		n := min(max(r.Machines, 0), 99)
		facts[FactHosts+alias] = strconv.Itoa(n) + "." + base64.RawURLEncoding.EncodeToString([]byte(name))
	}
	return facts
}

func hostAlias(s string) bool {
	if s == "" || len(s) > 24 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// FactHostRegions reads the regions from a probe's facts, by alias (nil: the server named none). A fact that isn't
// well formed is left out; a name is kept only as printable text (anything else: the alias in capitals), since it
// comes from a server the player may not have trusted yet.
func FactHostRegions(facts map[string]string) []HostRegion {
	var out []HostRegion
	for k, v := range facts {
		alias, ok := strings.CutPrefix(strings.ToLower(k), FactHosts)
		if !ok || !hostAlias(alias) {
			continue
		}
		count, enc, ok := strings.Cut(v, ".")
		n, err := strconv.Atoi(count)
		if !ok || err != nil || n < 0 || n > 99 {
			continue
		}
		name := strings.ToUpper(alias)
		if b, err := base64.RawURLEncoding.DecodeString(enc); err == nil && len(b) > 0 && len(b) <= maxHostName && printable(string(b)) {
			name = string(b)
		}
		out = append(out, HostRegion{Alias: alias, Name: name, Machines: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias < out[j].Alias })
	if len(out) > MaxHostFacts {
		out = out[:MaxHostFacts]
	}
	return out
}

func printable(s string) bool {
	if !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
