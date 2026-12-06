package economy

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"dawngate/server/internal/content"
)

// StoreFileName is the operator's store file beside Start-Server.exe (dgserver --store-file).
const StoreFileName = "store.ini"

// MaxPrice is the highest price store.ini may set, in Waypoints.
const MaxPrice = 1_000_000

// Value is one store.ini value: default, held, or a price (State Sold).
type Value struct {
	State State
	Price uint32 // Waypoints; only with State Sold
}

func (v Value) String() string {
	if v.State == Sold {
		return strconv.FormatUint(uint64(v.Price), 10)
	}
	return v.State.String()
}

// Line is one item line of store.ini: `<name> = default | held | <price>`.
type Line struct {
	N     int    // the line number, from 1
	Name  string // as written (an item's name or its English title, any case)
	Value Value
}

// StoreFile is the operator's store.ini as read (syntax only; Build matches its names against the content).
//
//	# comments on their own line (# or ;)
//	price.shaper_skin = 750      every sold shaper skin without a line of its own
//	price.ward = 400             every sold ward skin without a line of its own
//	custom = held                every custom skin without a line of its own: held, default or a price
//	Frost Ember = 1500           a shipped shaper or ward skin by name or title: default, held or a price
//	[custom]
//	Ember = 900                  a custom skin by name or title: default, held or a price
type StoreFile struct {
	Path      string
	TypePrice map[int]Line // by item type (content.ItemShaperSkin, content.ItemWardSkin)
	Custom    *Line        // `custom = …`; nil = held
	Items     []Line       // the shipped items' lines, in file order
	Customs   []Line       // the [custom] section's lines, in file order
}

// typeKeys are store.ini's price.<type> keys.
var typeKeys = map[string]int{
	"price.shaper_skin": content.ItemShaperSkin,
	"price.ward":        content.ItemWardSkin,
}

// ReadStoreFile reads store.ini. A missing file is an error (the flag names it on purpose).
func ReadStoreFile(path string) (*StoreFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseStoreFile(f, path)
}

// ParseStoreFile reads store.ini's syntax strictly: every line must be a comment, a blank line, the section [custom]
// or `key = value` with a known key form and a valid value, and no key may come twice in its section. Names are
// matched against the content later (Build).
func ParseStoreFile(r io.Reader, path string) (*StoreFile, error) {
	sf := &StoreFile{Path: path, TypePrice: map[int]Line{}}
	seen := map[string]int{}
	section := ""
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		raw := sc.Text()
		if n == 1 {
			raw = strings.TrimPrefix(raw, string(rune(0xFEFF))) // Notepad's byte order mark
		}
		s := strings.TrimSpace(raw)
		if s == "" || s[0] == '#' || s[0] == ';' {
			continue
		}
		fail := func(why string, args ...any) error {
			return fmt.Errorf("%s line %d: %s", path, n, fmt.Sprintf(why, args...))
		}
		if strings.HasPrefix(s, "[") {
			if !strings.EqualFold(s, "[custom]") {
				return nil, fail("unknown section %s (the only section is [custom], for custom skins)", s)
			}
			if section == "custom" {
				return nil, fail("[custom] comes twice")
			}
			section = "custom"
			continue
		}
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return nil, fail("%q is no `name = value` line", s)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" {
			return nil, fail("a line without a name")
		}
		key := section + "\x00" + strings.ToLower(k)
		if first, dup := seen[key]; dup {
			return nil, fail("%q was already set on line %d", k, first)
		}
		seen[key] = n
		lk := strings.ToLower(k)
		if section == "" && strings.HasPrefix(lk, "price.") {
			if lk == "price.announcer" {
				return nil, fail("announcer packs are not sold: every account owns them")
			}
			typ, known := typeKeys[lk]
			if !known {
				return nil, fail("unknown key %q (the type prices are price.shaper_skin and price.ward)", k)
			}
			p, err := parsePrice(v)
			if err != nil {
				return nil, fail("%s: %v", k, err)
			}
			sf.TypePrice[typ] = Line{N: n, Name: lk, Value: Value{State: Sold, Price: p}}
			continue
		}
		val, err := parseValue(v)
		if err != nil {
			return nil, fail("%s: %v", k, err)
		}
		l := Line{N: n, Name: k, Value: val}
		switch {
		case section == "" && lk == "custom":
			sf.Custom = &l
		case section == "":
			sf.Items = append(sf.Items, l)
		default:
			sf.Customs = append(sf.Customs, l)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return sf, nil
}

// parseValue reads `default`, `held` or a price.
func parseValue(v string) (Value, error) {
	switch strings.ToLower(v) {
	case "default":
		return Value{State: Default}, nil
	case "held":
		return Value{State: Held}, nil
	}
	p, err := parsePrice(v)
	if err != nil {
		return Value{}, fmt.Errorf("%q is not default, held or a price", v)
	}
	return Value{State: Sold, Price: p}, nil
}

// parsePrice reads a price in Waypoints, 1 to MaxPrice.
func parsePrice(v string) (uint32, error) {
	p, err := strconv.ParseUint(v, 10, 32)
	if err != nil || p < 1 || p > MaxPrice {
		return 0, fmt.Errorf("%q is no price (a whole number of Waypoints from 1 to %d)", v, MaxPrice)
	}
	return uint32(p), nil
}
