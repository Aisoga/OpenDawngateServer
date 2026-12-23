package modedit

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"dawngate/server/internal/moddist"
)

// The ways a player's work could get lost.

// named gives a mod's file another spelling.
func (r *rig) named(id, from, to string) string {
	r.t.Helper()
	p := filepath.Join(r.c.Mods, id, to)
	if err := os.Rename(filepath.Join(r.c.Mods, id, from), p); err != nil {
		r.t.Fatal(err)
	}
	if !exists(filepath.Join(r.c.Mods, id, from)) {
		r.t.Skip("this file system tells Mod.json and mod.json apart")
	}
	return p
}

func names(t testing.TB, dir string) (out []string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// A mod whose files are spelled Mod.JSON, Card.png and Maps: no call but a save changes them, and a save leaves one
// mod.json. The other files of the check are real links here.
func TestOtherSpelling(t *testing.T) {
	r := newRig(t, "", false)
	id := r.put(filepath.Join(testMods, "tm_maps"))
	text := r.read(id)
	card, _ := os.ReadFile(filepath.Join(testMods, "bad", "mod.card", "tm_bad", "card.png"))
	os.WriteFile(filepath.Join(r.c.Mods, id, "card.png"), card, 0o644)
	r.named(id, "card.png", "Card.png")
	r.named(id, "maps", "Maps")
	file := r.named(id, "mod.json", "Mod.JSON")
	before, was := hashTree(t, filepath.Join(r.c.Mods, id)), stat(t, file)
	same := func(after string) {
		t.Helper()
		if st := stat(t, file); r.read(id) != text || !st.ModTime().Equal(was.ModTime()) || hashTree(t, filepath.Join(r.c.Mods, id)) != before {
			t.Fatalf("%s changed the mod's files: %.60q", after, r.read(id))
		}
	}
	base := r.ok("/api/mod/"+id, nil)["sha256"]
	same("open")
	edit := strings.Replace(text, `"title": "`, `"title": "Other `, 1)
	for range 2 { // the first makes the folder, the second finds it
		c := r.ok("/api/check/"+id, object{"doc": doc(edit)})
		same("a check")
		if !slices.ContainsFunc(findings(c), func(f object) bool { return f["rule"] == "mod.files" && strings.HasPrefix(f["path"].(string), "Mod") }) {
			t.Error("the check hides that the game doesn't take a Mod.JSON")
		}
	}
	link := filepath.Join(r.s.scratch.dir, "check", id, "maps", "TM_ModMap", "map.json")
	if !os.SameFile(stat(t, link), stat(t, filepath.Join(r.c.Mods, id, "maps", "TM_ModMap", "map.json"))) {
		t.Error("the check has no links, so this test shows nothing")
	}
	r.ok("/api/check/"+id, object{"doc": doc(edit), "scripts": []string{"ability_Alpha_Q_SoulTear"}})
	same("a tooltip")
	n := r.ok("/api/copy/"+id, object{"title": "Copy"})["id"].(string)
	same("a copy")
	if got := names(t, filepath.Join(r.c.Mods, n)); !slices.Equal(got, []string{"card.png", "maps", "mod.json", "skins"}) {
		t.Errorf("the copy holds %v", got)
	}
	r.s.Close()
	same("the end")
	r.start()
	for _, d := range []string{edit, edit} { // the second has nothing to save
		v := r.ok("/api/save/"+id, object{"doc": doc(d), "base": base})
		base = v["sha256"]
		if got := names(t, filepath.Join(r.c.Mods, id)); !slices.Equal(got, []string{"Card.png", "Maps", "mod.json", "skins"}) || r.read(id) != edit {
			t.Errorf("after a save: %v %.60q", got, r.read(id))
		}
	}
	// a save without a change sets the name right too
	file = r.named(id, "mod.json", "MOD.JSON")
	r.ok("/api/save/"+id, object{"doc": doc(edit), "base": base})
	if got := names(t, filepath.Join(r.c.Mods, id)); !slices.Contains(got, "mod.json") || len(got) != 4 || r.read(id) != edit {
		t.Errorf("after a save without a change: %v", got)
	}
	// a deleted one comes back whole
	r.named(id, "mod.json", "MOD.JSON")
	d := r.ok("/api/delete/"+id, object{})
	r.ok("/api/undelete", object{"deleted": d["deleted"]})
	if r.read(id) != edit {
		t.Error("it came back changed")
	}
}

// Even a name nobody thought of can't bring a write to the mod's file: the scratch folder's file is always a new one.
func TestScratchWritesNewFiles(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	own := filepath.Join(r.c.Mods, "my_mod", "mod.json")
	for name, put := range map[string]func() (string, error){
		"check": func() (string, error) { return r.s.scratch.put("my_mod", filepath.Dir(own), []byte("{}")) },
		"vet":   func() (string, error) { return r.s.scratch.vet("my_mod", []byte("{}")) },
	} {
		dir, err := put()
		if err != nil {
			t.Fatal(err)
		}
		in := filepath.Join(dir, "mod.json")
		os.Remove(in)
		if err := os.Link(own, in); err != nil {
			t.Fatal(err)
		}
		if _, err := put(); err != nil || r.read("my_mod") != small {
			t.Fatalf("%s wrote through the link: %v %q", name, err, r.read("my_mod"))
		}
		if b, _ := os.ReadFile(in); string(b) != "{}" {
			t.Errorf("%s: %s", name, b)
		}
	}
}

// held runs a check that waits, starts call behind it, runs meanwhile, lets both end and gives call's answer.
func (r *rig) held(path string, body any, meanwhile func()) object {
	r.t.Helper()
	jobs := func(n int) func() bool {
		return func() bool { r.s.comp.mu.Lock(); defer r.s.comp.mu.Unlock(); return len(r.s.comp.jobs) == n }
	}
	r.wait("no job", jobs(0))
	stop, n := filepath.Join(r.fake, "go"), strings.Count(r.fakeLog(), "inspect wait")
	os.Remove(stop)
	done, got := make(chan bool), make(chan object, 1)
	go func() {
		r.call("/api/check/other", object{"doc": doc(strings.Replace(small, "My Mod", "wait", 1))})
		close(done)
	}()
	r.wait("the running check", func() bool { return strings.Count(r.fakeLog(), "inspect wait") > n })
	go func() {
		c, o := r.call(path, body)
		o["status"] = c
		got <- o
	}()
	r.wait("the waiting call", jobs(1))
	meanwhile()
	os.WriteFile(stop, nil, 0o644)
	<-done
	return <-got
}

// A draft that arrives while a save waits for the compiler is newer than what is saved: it stays, begun on the new file.
func TestDraftDuringSave(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	r.write("other", strings.Replace(small, "my_mod", "other", 1))
	r.ready()
	at := func(n string) string { return strings.Replace(small, "900", n, 1) }
	for _, c := range []struct{ what, before, saved, during, left string }{
		{"a newer draft", "", at("1"), at("2"), at("2")},
		{"the older draft of the same work", at("3"), at("4"), "", ""},
		{"the saved document again", "", at("5"), at("5"), ""},
		{"back to the draft before", at("6"), at("7"), at("6"), at("6")},
		{"back to the file before", "", at("8"), "disk", "disk"},
	} {
		disk := r.read("my_mod")
		if c.during == "disk" {
			c.during, c.left = disk, disk
		}
		base := r.ok("/api/mod/my_mod", nil)["sha256"]
		if c.before != "" {
			r.ok("/api/draft/my_mod", object{"doc": doc(c.before), "base": base})
		}
		v := r.held("/api/save/my_mod", object{"doc": doc(c.saved), "base": base}, func() {
			if c.during != "" {
				if d := r.ok("/api/draft/my_mod", object{"doc": doc(c.during), "base": base}); d["draft"] != true {
					t.Errorf("%s: %v", c.what, d)
				}
			}
		})
		if v["status"] != 200 || r.read("my_mod") != c.saved {
			t.Errorf("%s: %v", c.what, v)
		}
		o := r.ok("/api/mod/my_mod", nil)
		d, _ := o["draft"].(object)
		if c.left == "" {
			if d != nil {
				t.Errorf("%s stayed: %v", c.what, d)
			}
			continue
		}
		if d == nil || string(marshal(d["doc"])) != string(marshal(decoded(t, c.left))) || d["base"] != v["sha256"] || o["stale"] != nil {
			t.Errorf("%s: the draft is %v, stale %v", c.what, d, o["stale"])
		}
		r.ok("/api/draft/my_mod/drop", object{})
	}
	// the same while a draft is brought back
	r.ok("/api/draft/my_mod", object{"doc": doc(at("10")), "base": "x"})
	os.RemoveAll(filepath.Join(r.c.Mods, "my_mod"))
	v := r.held("/api/draft/my_mod/restore", object{}, func() {
		r.ok("/api/draft/my_mod", object{"doc": doc(at("11")), "base": "x"})
	})
	o := r.ok("/api/mod/my_mod", nil)
	if d, _ := o["draft"].(object); v["id"] != "my_mod" || d == nil || !strings.Contains(string(marshal(d["doc"])), "11") || o["stale"] != nil {
		t.Errorf("brought back: %v, %v", v, o)
	}
}

func decoded(t testing.TB, text string) (o object) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &o); err != nil {
		t.Fatal(err)
	}
	return o
}

// The folder of a mod is there but its mod.json is gone: its draft comes back as a new mod beside the leftover folder.
func TestDraftOfLeftoverFolder(t *testing.T) {
	r := newRig(t, "", false)
	for _, id := range []string{"my_mod", "duels"} {
		r.write(id, strings.Replace(small, "my_mod", id, 1))
		r.ok("/api/draft/"+id, object{"doc": doc(strings.NewReplacer("900", "901", "my_mod", id).Replace(small)), "base": "x"})
		dir := filepath.Join(r.c.Mods, id)
		os.WriteFile(filepath.Join(dir, "card.png"), []byte("mine"), 0o644)
		os.Remove(filepath.Join(dir, "mod.json"))
		if d := r.ok("/api/state", nil)["drafts"].([]any); len(d) != 1 || d[0].(object)["id"] != id {
			t.Fatalf("offered: %v", d)
		}
		before := hashTree(t, dir)
		got, _ := r.ok("/api/draft/"+id+"/restore", object{})["id"].(string)
		if m := r.modOf(got); got == id || m == nil || m["reads"] != true || !strings.Contains(r.read(got), "901") || !strings.Contains(r.read(got), `"`+got+`"`) {
			t.Errorf("%s came back as %q: %v", id, got, m)
		}
		if hashTree(t, dir) != before {
			t.Error("the leftover folder was touched")
		}
		if d := r.ok("/api/state", nil)["drafts"].([]any); len(d) != 0 {
			t.Errorf("still offered: %v", d)
		}
		r.refused("/api/draft/"+id+"/restore", object{}, 404, "gone")
	}
}

// A server's mod whose files can't be read at the moment stays the server's: only a real difference makes it the player's.
func TestServersModUnreadable(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	r.deliver("my_mod")
	r.ready()
	base, edit := sum([]byte(small)), doc(strings.Replace(small, "900", "901", 1))
	before := hashTree(t, r.c.Mods)
	refused := func(what string) {
		t.Helper()
		for _, c := range []struct {
			path string
			body object
		}{{"/api/save/my_mod", object{"doc": edit, "base": base}}, {"/api/draft/my_mod", object{"doc": edit, "base": base}}, {"/api/delete/my_mod", object{}}} {
			t.Log(what, r.refused(c.path, c.body, 403, "server"))
		}
		if hashTree(t, r.c.Mods) != before || exists(filepath.Join(r.c.Data, "drafts", "my_mod.json")) || exists(filepath.Join(r.c.Data, "deleted")) {
			t.Fatalf("%s: something was written", what)
		}
	}
	refused("the server's")
	folder, marker := folderPackage, readMarker
	defer func() { folderPackage, readMarker = folder, marker }()
	for _, err := range []error{&fs.PathError{Op: "open", Path: "maps", Err: fs.ErrPermission}, os.NewSyscallError("readdir", errors.New("an I/O error"))} {
		folderPackage = func(string, string) (*moddist.Package, error) { return nil, err }
		refused("the folder can't be listed:")
	}
	folderPackage = func(dir, id string) (*moddist.Package, error) { // listed, then a file can't be read
		p, err := folder(dir, id)
		if err == nil {
			p.Files[0].Open = func() (io.ReadCloser, error) { return nil, fs.ErrPermission }
		}
		return p, err
	}
	refused("a file can't be read:")
	folderPackage = folder
	readMarker = func(string) ([]byte, error) { return nil, &fs.PathError{Op: "open", Path: "x", Err: fs.ErrPermission} }
	refused("the record of the delivery can't be read:")
	readMarker = marker
	// a file no bundle has is a difference, and so is another byte
	os.WriteFile(filepath.Join(r.c.Mods, "my_mod", "notes.txt"), []byte("mine"), 0o644)
	r.ok("/api/draft/my_mod", object{"doc": edit, "base": base})
	os.Remove(filepath.Join(r.c.Mods, "my_mod", "notes.txt"))
	r.write("my_mod", small+"\n")
	r.ok("/api/save/my_mod", object{"doc": edit, "base": sum([]byte(small + "\n"))})
}

// The program ends in the middle of a delete or its way back between two disks: the next start finishes it or takes it
// back. The mod is whole in one of the two places, and nothing half is left in either.
func TestMoveCrash(t *testing.T) {
	disk, ren, rem := otherDisk, rename, removeAll
	defer func() { otherDisk, rename, removeAll = disk, ren, rem }()
	otherDisk = func(string, string) bool { return true }
	for _, back := range []bool{false, true} {
		for step := range 5 { // 0: while it copies; 1, 2: before each rename; 3: before the removal; 4: in its middle
			r := newRig(t, "", true)
			id := r.put(filepath.Join(testMods, "tm_maps"))
			whole := treeOf(t, filepath.Join(r.c.Mods, id))
			r.ok("/api/draft/"+id, object{"doc": doc(`{"title": "Draft"}`), "base": "x"})
			req, call := httptest.NewRequest("POST", "/", strings.NewReader("{}")), r.s.deleteMod
			req.SetPathValue("id", id)
			if back {
				d := r.ok("/api/delete/"+id, object{})
				req, call = httptest.NewRequest("POST", "/", strings.NewReader(`{"deleted": "`+d["deleted"].(string)+`"}`)), r.s.undelete
			}
			crash(call, req, step)
			if step == 0 { // the copy is not whole
				for _, dir := range []string{r.c.Mods, filepath.Join(r.c.Data, "deleted")} {
					filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
						if err == nil && strings.Contains(p, ".tmp") && d.Name() == "map.json" {
							os.Remove(p)
						}
						return nil
					})
				}
			}
			r.s.Close()
			r.start()
			var found []string
			for _, dir := range []string{r.c.Mods, filepath.Join(r.c.Data, "deleted")} {
				ents, _ := os.ReadDir(dir)
				for _, e := range ents {
					if p := filepath.Join(dir, e.Name()); e.IsDir() {
						found = append(found, p)
						if treeOf(t, p) != whole {
							t.Errorf("back %v, step %d: %s isn't whole", back, step, p)
						}
					}
				}
			}
			if len(found) != 1 || strings.HasPrefix(filepath.Base(found[0]), ".") || strings.HasSuffix(found[0], ".tmp") {
				t.Errorf("back %v, step %d: left %v", back, step, found)
				continue
			}
			// whichever place it is in, the calls reach it, and its draft
			if filepath.Dir(found[0]) != r.c.Mods {
				r.ok("/api/undelete", object{"deleted": filepath.Base(found[0])})
			}
			if o := r.ok("/api/mod/"+id, nil); o["draft"] == nil {
				t.Errorf("back %v, step %d: the draft is lost", back, step)
			}
		}
	}
}

// crash runs a call that ends for good at a step, with nothing after it.
func crash(call func(*http.Request) (any, error), req *http.Request, step int) {
	at := 0
	end := func(n int) {
		if at++; at == max(n, 1) {
			runtime.Goexit()
		}
	}
	ren, rem := rename, removeAll
	defer func() { rename, removeAll = ren, rem }()
	rename = func(from, to string) error { end(step); return ren(from, to) }
	removeAll = func(p string) error {
		if step == 4 {
			os.Remove(filepath.Join(p, "mod.json"))
			runtime.Goexit()
		}
		end(step)
		return rem(p)
	}
	done := make(chan bool)
	go func() { defer close(done); call(req) }()
	<-done
}

// treeOf is a folder's names and bytes.
func treeOf(t testing.TB, dir string) string {
	t.Helper()
	var b strings.Builder
	if err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			b.WriteString(p + "/\n")
			return err
		}
		x, err := os.ReadFile(filepath.Join(dir, p))
		b.WriteString(p + " " + sum(x) + "\n")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A file with a typing mistake is told in plain words, with the line; the parser's own words are for the log.
func TestTypingMistake(t *testing.T) {
	for text, want := range map[string]string{
		"{\"id\":":                  "Its mod.json is cut off or has a typing mistake near line 1.",
		"":                          "Its mod.json is cut off or has a typing mistake near line 1.",
		small[:60] + "\n\n":         "Its mod.json is cut off or has a typing mistake near line 5.",
		small + "}":                 "Its mod.json is cut off or has a typing mistake near line 7.",
		"{\n  \"format\": 1,,\n}\n": "Its mod.json is cut off or has a typing mistake near line 2.",
		small:                       "",
		"[1]":                       "Its mod.json has a mistake near line 1: a group in { } belongs there.",
		"{\n  \"format\": 1,\n  \"title\": oops\n}":                                      "Its mod.json is cut off or has a typing mistake near line 3.",
		"{\n  \"levelling\": {\n    \"points\": [1,\n \"a\"]}\n}":                        "Its mod.json has a mistake near line 4: a whole number belongs there.",
		"{\n  \"interface\": 1.5\n}":                                                     "Its mod.json has a mistake near line 2: a whole number belongs there.",
		"{\n  \"economy\": {\"xp\": {\"minions\": true}}\n}":                             "Its mod.json has a mistake near line 2: a number belongs there.",
		"{\n  \"items\": {}\n}":                                                          "Its mod.json has a mistake near line 2: a list belongs there.",
		"{\n  \"rules\": {\"xp\": 2}\n}":                                                 "Its mod.json has a mistake near line 2: a group in { } belongs there.",
		"{\n  \"rules\": {\"surrender\": {\"allowed\": 1}}\n}":                           "Its mod.json has a mistake near line 2: true or false belongs there.",
		"{\n  \"title\": \"maps\",\n\n  \"maps\": 5\n}":                                  "Its mod.json has a mistake near line 4: a list of maps belongs there.",
		"{\n  \"shapers\": {\"edits\": [{\"shapers\": \"all\"},\n {\"shapers\": 4}]}\n}": "Its mod.json has a mistake near line 3: a list of shapers belongs there.",
		"{\n  \"rules\": {\n    \"godl\": 1}\n}":                                         "Its mod.json has a word near line 3 that this version doesn't know: \"godl\".",
		// a word that belongs elsewhere: the line of the wrong one, not of the first
		"{\n \"format\": 1,\n \"rules\": {\n  \"victory\": {\n   \"minutes\": 3,\n   \"kills\": 20}},\n \"economy\": {\n  \"xp\": {\n   \"minions\": 2},\n  \"kills\": 1}\n}": "Its mod.json has a word near line 10 that this version doesn't know: \"kills\".",
		"{\n \"Rules\": {\"Victory\": {\"KILLS\": 1}},\n \"items\": [{\"item\": \"X\"},\n  {\"kills\": 2}]\n}":                                                                "Its mod.json has a word near line 4 that this version doesn't know: \"kills\".",
		"{\n \"economy\": {\"permanentStats\": {\"stats\": {\"kills\": {}}}},\n \"rules\": {\"start\": 1}\n}":                                                                 "Its mod.json has a word near line 3 that this version doesn't know: \"start\".",
	} {
		if got := readProblem([]byte(text)); got != want {
			t.Errorf("%q: %s", text, got)
		}
	}
	r := newRig(t, "", true)
	r.write("my_mod", `{"id":`)
	r.ok("/api/state", nil)
	r.ok("/api/state", nil)
	if m := r.modOf("my_mod"); !strings.HasSuffix(m["problem"].(string), "near line 1.") || strings.Count(r.logged(), "unexpected EOF") != 1 {
		t.Errorf("%v\n%s", m, r.logged())
	}
}

func TestUmlauts(t *testing.T) {
	for title, want := range map[string]string{"Größe": "groesse", "Übung ÄÖ": "uebung_aeoe", "Café": "caf"} {
		if got := slug(title); got != want {
			t.Errorf("%s: %s", title, got)
		}
	}
}
