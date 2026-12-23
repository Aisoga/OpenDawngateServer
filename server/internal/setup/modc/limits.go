package modc

import (
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
)

// The package's limits and numbers (MODFIX2: R5's limits before any work, R4's numbers a chunk or a record can hold).

// walkBudget is what limits' walk reads at most: one entry past MaxPackageFiles tells it is over.
type walkBudget struct {
	entries     int
	bytes       int64
	maps, skins int
	link        string // the first link found (its path in the package; "." the folder itself)
}

// plain says whether a type is a plain file or folder: not a symbolic link, a junction (Go reports one as a symbolic
// link or as irregular, by version), another reparse point, a device, a pipe or a socket.
func plain(t fs.FileMode) bool { return t.Type() == 0 || t.Type() == fs.ModeDir }

// walk counts dir's entries (folders and files at any depth) until a count passes its limit; false when one does, or
// when an entry (or dir itself) is a link (MODFIX2-GO round 2, F4: nothing is read through one). A directory is read
// in small slices, so even a folder with a million entries costs only the slices up to the limit.
func (w *walkBudget) walk(dir, rel string) bool {
	if st, err := os.Lstat(dir); err == nil && !plain(st.Mode()) {
		w.link = rel
		if rel == "" {
			w.link = "."
		}
		return false
	}
	f, err := os.Open(dir)
	if err != nil {
		return true // an unreadable folder: files() says so
	}
	defer f.Close()
	for {
		ents, err := f.ReadDir(64)
		for _, e := range ents {
			if w.entries++; w.entries > MaxPackageFiles {
				return false
			}
			sub := e.Name()
			if rel != "" {
				sub = rel + "/" + e.Name()
			}
			if !plain(e.Type()) {
				w.link = sub
				return false
			}
			switch {
			case e.IsDir() && rel == MapsDir:
				w.maps++
			case e.IsDir() && rel == SkinsDir:
				w.skins++
			}
			if w.maps > MaxBundledMaps || w.skins > MaxBundledSkins {
				return false
			}
			switch {
			case e.Type().IsRegular():
				if info, err := e.Info(); err == nil {
					if w.bytes += info.Size(); w.bytes > MaxPackageBytes {
						return false
					}
				}
			case e.IsDir():
				if !w.walk(filepath.Join(dir, e.Name()), sub) {
					return false
				}
			}
		}
		if err == io.EOF || len(ents) == 0 || err != nil {
			return true
		}
	}
}

// limits measures the package folder before anything in it is read (mod.limit): its entries and bytes, the bundled
// maps' and skins' folders; mod.json's size keeps mod.json's own rule. false: a limit is passed and Check reads no
// further.
func (c *checker) limits() bool {
	ok := true
	if st, err := os.Stat(filepath.Join(c.dir, FileName)); err == nil && st.Size() > MaxJSONBytes {
		c.errorf(RuleJSON, FileName, "%s is %d bytes, more than %d", FileName, st.Size(), MaxJSONBytes)
		ok = false
	}
	w := &walkBudget{}
	if !w.walk(c.dir, "") {
		switch {
		case w.link != "":
			c.errorf(RuleFiles, w.link, "a link (a symbolic link, a junction or another reparse point): a mod's folder "+
				"holds only plain files and folders, and nothing in it is read through a link")
		case w.maps > MaxBundledMaps:
			c.errorf(RuleLimit, MapsDir, "more than %d bundled maps: a mod brings at most %d", MaxBundledMaps, MaxBundledMaps)
		case w.skins > MaxBundledSkins:
			c.errorf(RuleLimit, SkinsDir, "more than %d bundled skins: a mod brings at most %d", MaxBundledSkins,
				MaxBundledSkins)
		case w.entries > MaxPackageFiles:
			c.errorf(RuleLimit, "", "the folder holds more than %d files and folders", MaxPackageFiles)
		default:
			c.errorf(RuleLimit, "", "the folder's files have more than %d MB", MaxPackageBytes>>20)
		}
		ok = false
	}
	return ok
}

// counts are mod.json's own counts (mod.limit), checked before its blocks: false when one is past its limit, and
// Check checks nothing more.
func (c *checker) counts() bool {
	m := c.m
	if a := m.Abilities; a != nil && len(a.Exceptions) > MaxExceptions {
		c.errorf(RuleLimit, "abilities.exceptions", "%d exceptions: at most %d", len(a.Exceptions), MaxExceptions)
		c.overLimit = true
	}
	if a := m.Abilities; a != nil && len(a.Numbers) > MaxNumbers {
		c.errorf(RuleLimit, "abilities.numbers", "%d single numbers: at most %d", len(a.Numbers), MaxNumbers)
		c.overLimit = true
	}
	if s := m.Shapers; s != nil && len(s.Edits) > MaxEdits {
		c.errorf(RuleLimit, "shapers.edits", "%d edits: at most %d", len(s.Edits), MaxEdits)
		c.overLimit = true
	}
	if s := m.Maps; s != nil && len(s.List) > MaxMapList {
		c.errorf(RuleLimit, "maps", "%d listed maps: at most %d", len(s.List), MaxMapList)
		c.overLimit = true
	}
	if n := len(m.Items); n > MaxItems {
		c.errorf(RuleLimit, "items", "%d items: at most %d", n, MaxItems)
		c.overLimit = true
	}
	return !c.overLimit
}

// numbers refuses every number of mod.json that isn't finite or doesn't fit a float32 (mod.number): the game holds
// its numbers as float32, and a chunk's or a record's writer refuses the rest. Every float member of the Mod and its
// blocks, found by reflection, so a member added later is checked too.
func (c *checker) numbers() {
	walkNumbers(reflect.ValueOf(c.m).Elem(), "", func(path string, v float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > math.MaxFloat32 {
			c.errorf(RuleNumber, path, "%v: a number of mod.json is finite and at most %g either way (a float32)", v,
				math.MaxFloat32)
		}
	})
}

// walkNumbers calls f for every float in v with its mod.json path.
func walkNumbers(v reflect.Value, path string, f func(string, float64)) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			walkNumbers(v.Elem(), path, f)
		}
	case reflect.Float32, reflect.Float64:
		f(path, v.Float())
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walkNumbers(v.Index(i), fmt.Sprintf("%s[%d]", path, i), f)
		}
	case reflect.Map:
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
		for _, k := range keys {
			walkNumbers(v.MapIndex(k), joinPath(path, fmt.Sprint(k.Interface())), f)
		}
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			name, _, _ := strings.Cut(sf.Tag.Get("json"), ",")
			if !sf.IsExported() || name == "-" {
				continue
			}
			if name == "" {
				name = sf.Name
			}
			walkNumbers(v.Field(i), joinPath(path, name), f)
		}
	}
}

func joinPath(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}
