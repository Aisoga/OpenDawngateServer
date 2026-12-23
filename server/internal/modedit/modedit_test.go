package modedit

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/modctool"
	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup/mapmm"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/modc/modctest"
	"dawngate/server/internal/setup/testgame"
)

// The tests' compiler is this program: --modc is the real command line, --fake <folder> one that does as the mod's
// title says (fakeServe).
func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == "--modc" {
		os.Exit(modctool.Run(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 3 && os.Args[1] == "--fake" {
		if os.Args[3] == "serve" {
			fakeServe(os.Args[2])
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const (
	testMods  = "../../testdata/mods"
	pagesDir  = "../../../modedit"
	waitLimit = 20 * time.Second
)

// fakeServe answers as modc serve does and writes a line for each request into <dir>\log: the command and the mod's
// title. An inspect of a mod titled "die" ends the process, one titled "wait" waits for the file <dir>\go.
func fakeServe(dir string) {
	log, _ := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(log, "start")
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var q request
		json.Unmarshal(in.Bytes(), &q)
		var m struct{ Title string }
		b, _ := os.ReadFile(filepath.Join(q.Mod, "mod.json"))
		json.Unmarshal(b, &m)
		fmt.Fprintln(log, strings.TrimSpace(q.Cmd+" "+m.Title))
		result := any(map[string]any{"ok": true, "findings": []any{}, "title": m.Title, "interface": 3})
		if q.Cmd == "inspect" {
			switch m.Title {
			case "die":
				os.Exit(3)
			case "wait":
				for i := 0; !exists(filepath.Join(dir, "go")) && i < 2000; i++ {
					time.Sleep(10 * time.Millisecond)
				}
			}
		}
		a, _ := json.Marshal(map[string]any{"id": q.ID, "ok": true, "result": result})
		fmt.Println(string(a))
	}
}

// rig is a backend with folders of its own behind an HTTP server.
type rig struct {
	t    testing.TB
	c    Config
	s    *Server
	url  string
	fake string // the fake compiler's folder

	mu  sync.Mutex
	log []string
}

// newRig starts a backend. copy "" is a made-up copy; fake: the compiler is the fake one.
func newRig(t testing.TB, copy string, fake bool) *rig {
	t.Helper()
	dir := t.TempDir()
	r := &rig{t: t}
	if copy == "" {
		copy = filepath.Join(dir, "copy")
		if err := modctest.WriteBasics(copy); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pages := pagesDir
	if _, err := os.Stat(filepath.Join(pages, "templates")); err != nil { // a checkout without the page
		pages = filepath.Join(dir, "pages")
		os.MkdirAll(filepath.Join(pages, "templates"), 0o755)
		os.WriteFile(filepath.Join(pages, "templates", "templates.json"), []byte(`[{"id": "empty", "title": "Empty", "line": "x"}]`), 0o644)
	}
	r.c = Config{Exe: exe, Args: []string{"--modc"}, Mods: filepath.Join(dir, "mods"), Copy: copy,
		Data: filepath.Join(dir, "data", "mod-editor"), Art: filepath.Join(dir, "data", "launcher", "art"), Pages: pages,
		Version: "0.1.0", Logf: func(f string, a ...any) {
			r.mu.Lock()
			r.log = append(r.log, fmt.Sprintf(f, a...))
			r.mu.Unlock()
		}}
	if fake {
		r.fake = filepath.Join(dir, "fake")
		os.MkdirAll(r.fake, 0o755)
		r.c.Args = []string{"--fake", r.fake}
	}
	os.MkdirAll(r.c.Mods, 0o755)
	r.start()
	return r
}

func (r *rig) start() {
	s := New(r.c)
	h := httptest.NewServer(s)
	r.s, r.url = s, h.URL
	r.t.Cleanup(func() { h.Close(); s.Close() })
}

func (r *rig) logged() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.log, "\n")
}

type object = map[string]any

// call does a call and decodes its answer; body nil: GET.
func (r *rig) call(path string, body any) (int, object) {
	r.t.Helper()
	var res *http.Response
	var err error
	if body == nil {
		res, err = http.Get(r.url + path)
	} else {
		res, err = http.Post(r.url+path, "application/json", bytes.NewReader(marshal(body))) // "&" as JSON.stringify has it
	}
	if err != nil {
		r.t.Error(err)
		return 0, nil
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var o object
	if err := json.Unmarshal(b, &o); err != nil {
		r.t.Errorf("%s: %d %.200s: %v", path, res.StatusCode, b, err)
	}
	return res.StatusCode, o
}

// ok is a call that must work.
func (r *rig) ok(path string, body any) object {
	r.t.Helper()
	code, o := r.call(path, body)
	if code != 200 {
		r.t.Fatalf("%s: %d %v\n%s", path, code, o, r.logged())
	}
	return o
}

// refused is a call that must be refused with a code and a sentence.
func (r *rig) refused(path string, body any, status int, code string) string {
	r.t.Helper()
	got, o := r.call(path, body)
	msg, _ := o["error"].(string)
	if got != status || o["code"] != code || o["ok"] != false || !strings.HasSuffix(msg, ".") || len(msg) < 20 {
		r.t.Errorf("%s: %d %v, want %d %s", path, got, o, status, code)
	}
	return msg
}

func (r *rig) wait(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(waitLimit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	r.t.Fatalf("waited for %s\n%s", what, r.logged())
}

func (r *rig) ready() {
	r.t.Helper()
	r.wait("the compiler", func() bool {
		return r.ok("/api/state", nil)["compiler"].(object)["state"] == compilerReady
	})
}

// put copies a mod folder of the fixtures into the mods folder.
func (r *rig) put(from string) string {
	r.t.Helper()
	id := filepath.Base(from)
	if err := os.CopyFS(filepath.Join(r.c.Mods, id), os.DirFS(from)); err != nil {
		r.t.Fatal(err)
	}
	return id
}

// write makes a mod with a mod.json of the given text.
func (r *rig) write(id, text string) string {
	r.t.Helper()
	os.MkdirAll(filepath.Join(r.c.Mods, id), 0o755)
	if err := os.WriteFile(filepath.Join(r.c.Mods, id, "mod.json"), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) read(id string) string {
	b, err := os.ReadFile(filepath.Join(r.c.Mods, id, "mod.json"))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(b)
}

func (r *rig) modOf(id string) object {
	r.t.Helper()
	for _, m := range r.ok("/api/state", nil)["mods"].([]any) {
		if m.(object)["id"] == id {
			return m.(object)
		}
	}
	return nil
}

// deliver makes a mod of the mods folder one that came from a server.
func (r *rig) deliver(id string) {
	r.t.Helper()
	p, err := moddist.FolderPackage(filepath.Join(r.c.Mods, id), id)
	if err != nil {
		r.t.Fatal(err)
	}
	h, _, err := p.Hash()
	if err != nil {
		r.t.Fatal(err)
	}
	if err := moddist.WriteMarker(r.c.Mods, moddist.Marker{Server: "Test Server", ID: id, Package: h, Version: strings.Repeat("ab", 32)},
		time.Now()); err != nil {
		r.t.Fatal(err)
	}
}

// hashTree hashes a folder: its names, types, attributes, times and bytes.
func hashTree(t testing.TB, dir string) string {
	t.Helper()
	h := sha256.New()
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %v\n", p, st.Mode())
		if !d.IsDir() {
			fmt.Fprintln(h, st.Size(), st.ModTime().UnixNano())
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			h.Write(b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func findings(o object) (out []object) {
	for _, f := range o["inspect"].(object)["findings"].([]any) {
		out = append(out, f.(object))
	}
	return out
}

// A3: every good fixture is listed, opens, checks without an error on the game's own files, and saves nothing when
// nothing changed.
func TestGoodFixtures(t *testing.T) {
	r := newRig(t, testgame.Dir(t), false)
	var ids []string
	for _, m := range []string{"tm_ranks", "tm_rules", "tm_maps", "interface2/tm_economy", "interface3/tm_xpkinds", "permanent/tm_permanent"} {
		ids = append(ids, r.put(filepath.Join(testMods, m)))
	}
	r.ready()
	for _, id := range ids {
		m := r.modOf(id)
		if m == nil || m["own"] != true || m["reads"] != true || m["problem"] != nil || m["maps"] != (id == "tm_maps") ||
			m["skins"] != (id == "tm_maps") || m["draft"] != false {
			t.Errorf("%s in the list: %v", id, m)
		}
		o := r.ok("/api/mod/"+id, nil)
		text := o["text"].(string)
		if o["own"] != true || text != r.read(id) || o["sha256"] != sum([]byte(text)) {
			t.Errorf("%s: opened %v", id, o)
		}
		for _, body := range []object{{}, {"doc": json.RawMessage(text)}} {
			c := r.ok("/api/check/"+id, body)
			if c["inspect"].(object)["ok"] != true {
				t.Errorf("%s: %v", id, findings(c))
			}
		}
		before := hashTree(t, filepath.Join(r.c.Mods, id))
		v := r.ok("/api/save/"+id, object{"doc": json.RawMessage(text), "base": o["sha256"]})
		if v["written"] != false || v["sha256"] != o["sha256"] || hashTree(t, filepath.Join(r.c.Mods, id)) != before {
			t.Errorf("%s: an unchanged save: %v", id, v["written"])
		}
	}
	c := r.ok("/api/check/tm_ranks", object{"scripts": []string{"ability_Alpha_Q_SoulTear", "no_such"}})
	tips := c["tooltips"].([]any)
	if len(tips) != 2 || !strings.Contains(tips[0].(object)["text"].(string), "60/100/140/180/220/260") || tips[1].(object)["error"] == nil {
		t.Errorf("tooltips: %v", tips)
	}
}

// A3: every bad fixture is listed with the reason or gives its rule's finding, which never names our scratch folder.
// The one the editor sets right itself (mod.needs-interface) gives none.
func TestBadFixtures(t *testing.T) {
	r := newRig(t, "", false)
	dirs, err := os.ReadDir(filepath.Join(testMods, "bad"))
	if err != nil || len(dirs) < 40 {
		t.Fatal(len(dirs), err)
	}
	for _, d := range dirs {
		rule := d.Name()
		id := r.put(filepath.Join(testMods, "bad", rule, "tm_bad"))
		m := r.modOf(id)
		if m == nil {
			t.Fatalf("%s isn't listed", rule)
		}
		if unread := rule == "mod.json" || rule == "mod.format"; (m["reads"] == false) != unread || (m["problem"] != nil) != unread {
			t.Errorf("%s in the list: %v", rule, m)
		}
		r.ok("/api/mod/"+id, nil)
		c := r.ok("/api/check/"+id, object{})
		found := false
		for _, f := range findings(c) {
			found = found || f["rule"] == rule
			if msg := f["message"].(string); strings.Contains(msg, "work") && strings.Contains(msg, filepath.Base(r.s.scratch.dir)) {
				t.Errorf("%s: the message names the scratch folder: %s", rule, msg)
			}
		}
		if found == (rule == "mod.needs-interface") {
			t.Errorf("%s: %v", rule, findings(c))
		}
		os.RemoveAll(filepath.Join(r.c.Mods, id))
	}
	r.write("Big Mod", `{}`)
	if m := r.modOf("Big Mod"); m == nil || m["reads"] != false || !strings.Contains(m["problem"].(string), "small letters") {
		t.Errorf("a folder no mod can have: %v", m)
	}
}

const small = "{\n  \"format\": 1,\n  \"id\": \"my_mod\",\n  \"title\": \"My Mod\",\n  \"rules\": {\"gold\": {\"start\": 900}}\n}\n"

func doc(text string) json.RawMessage { return json.RawMessage(text) }

// A4: a server's mod can be opened, checked and copied; a save, a delete and a draft are refused, and none of it
// changes its folder, nor does the end of the editor.
func TestDelivered(t *testing.T) {
	r := newRig(t, "", false)
	id := r.put(filepath.Join(testMods, "tm_maps"))
	card, _ := os.ReadFile(filepath.Join(testMods, "bad", "mod.card", "tm_bad", "card.png"))
	os.WriteFile(filepath.Join(r.c.Mods, id, "card.png"), card, 0o644)
	r.deliver(id)
	before := hashTree(t, filepath.Join(r.c.Mods, id))
	if m := r.modOf(id); m["own"] != false || m["server"] != "Test Server" {
		t.Errorf("listed as %v", m)
	}
	o := r.ok("/api/mod/"+id, nil)
	if o["own"] != false || o["server"] != "Test Server" {
		t.Errorf("opened as %v", o)
	}
	edit := doc(strings.Replace(o["text"].(string), `"title": "`, `"title": "X`, 1))
	r.ok("/api/check/"+id, object{"doc": edit})
	if !os.SameFile(stat(t, filepath.Join(r.s.scratch.dir, "check", id, "maps", "TM_ModMap", "map.json")),
		stat(t, filepath.Join(r.c.Mods, id, "maps", "TM_ModMap", "map.json"))) {
		t.Error("the check's map isn't a hard link") // else this test wouldn't show that links are safe
	}
	for _, path := range []string{"save", "draft"} {
		msg := r.refused("/api/"+path+"/"+id, object{"doc": edit, "base": o["sha256"], "overwrite": true}, 403, "server")
		if !strings.Contains(msg, "Test Server") {
			t.Error(msg)
		}
	}
	r.refused("/api/delete/"+id, object{}, 403, "server")
	c := r.ok("/api/copy/"+id, object{"title": "Mine"})
	mine := c["id"].(string)
	if mine <= id || !strings.Contains(c["note"].(string), "Test Own Maps") {
		t.Errorf("the copy: %v", c)
	}
	r.s.Close()
	if hashTree(t, filepath.Join(r.c.Mods, id)) != before {
		t.Error("the server's mod changed")
	}
	r.start()
	m := r.modOf(mine)
	if m == nil || m["own"] != true || m["title"] != "Mine" || m["description"] != nil || m["maps"] != true || m["skins"] != true {
		t.Errorf("the copy in the list: %v", m)
	}
	for _, f := range []string{"card.png", "maps/TM_ModMap/map.json", "skins/kindra_tmmod/skin.json"} {
		a, err1 := os.ReadFile(filepath.Join(r.c.Mods, id, f))
		b, err2 := os.ReadFile(filepath.Join(r.c.Mods, mine, f))
		if err1 != nil || err2 != nil || !bytes.Equal(a, b) {
			t.Errorf("%s: %v %v", f, err1, err2)
		}
		if err1 == nil && err2 == nil && os.SameFile(stat(t, filepath.Join(r.c.Mods, id, f)), stat(t, filepath.Join(r.c.Mods, mine, f))) {
			t.Errorf("%s of the copy is the server's file itself", f)
		}
	}
	// changed since the delivery (another size or not): the player's own, as Start-Client sees it
	file := filepath.Join(r.c.Mods, id, "mod.json")
	st := stat(t, file)
	b, _ := os.ReadFile(file)
	os.WriteFile(file, bytes.Replace(b, []byte("Own"), []byte("OWN"), 1), 0o644)
	os.Chtimes(file, st.ModTime(), st.ModTime()) // even with the old time: the hash is made anew
	r.ok("/api/delete/"+id, object{})
}

func stat(t testing.TB, p string) os.FileInfo {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// A5: a file changed on the disk refuses a save until the page says overwrite; a save that ends before its rename
// leaves the old file and nothing else.
func TestSave(t *testing.T) {
	r := newRig(t, "", false)
	r.write("my_mod", small)
	base := r.ok("/api/mod/my_mod", nil)["sha256"]
	v := r.ok("/api/save/my_mod", object{"doc": doc(`{"format":1,"id":"my_mod","title":"My Mod","rules":{"gold":{"start":950}}}`), "base": base})
	if want := strings.Replace(small, "900", "950", 1); v["written"] != true || v["text"] != want || r.read("my_mod") != want {
		t.Errorf("one number: %v", v)
	}
	// changed outside
	outside := strings.Replace(small, "900", "1000", 1)
	r.write("my_mod", outside)
	edit := object{"doc": doc(strings.Replace(small, "My Mod", "A & <B>", 1)), "base": v["sha256"]}
	r.refused("/api/save/my_mod", edit, 409, "changed")
	if r.read("my_mod") != outside {
		t.Error("the refused save wrote")
	}
	// interrupted
	rename = func(string, string) error { return os.ErrPermission }
	edit["overwrite"] = true
	r.refused("/api/save/my_mod", edit, 500, "failed")
	rename = os.Rename
	if ents, _ := os.ReadDir(r.c.Mods); r.read("my_mod") != outside || len(ents) != 1 {
		t.Errorf("after an interrupted save: %v", ents)
	}
	if v = r.ok("/api/save/my_mod", edit); r.read("my_mod") != strings.Replace(small, "My Mod", "A & <B>", 1) {
		t.Errorf("overwritten: %v", v)
	}
	base = v["sha256"]
	// what isn't format 1 is refused, a rule's mistake isn't
	r.refused("/api/save/my_mod", object{"doc": doc(strings.Replace(small, `"rules"`, `"ruels"`, 1)), "base": base}, 422, "unreadable")
	r.refused("/api/save/my_mod", object{"doc": doc(strings.Replace(small, `"my_mod"`, `"other"`, 1)), "base": base}, 400, "request")
	r.refused("/api/save/my_mod", object{"doc": doc(`[1]`), "base": base}, 400, "request")
	r.refused("/api/save/my_mod", object{"base": base}, 400, "request")
	v = r.ok("/api/save/my_mod", object{"doc": doc(strings.Replace(small, "900", "-5", 1)), "base": base})
	if v["written"] != true {
		t.Error("work with a mistake in it isn't saved")
	}
	if n := len(r.modOf("my_mod")); r.modOf("my_mod")["reads"] != true {
		t.Error(n)
	}
}

// R5: the interface goes up when the compiler asks for it, as far as it asks, and never down.
func TestInterface(t *testing.T) {
	r := newRig(t, "", false)
	r.write("my_mod", small)
	base := r.ok("/api/mod/my_mod", nil)["sha256"]
	for _, c := range []struct{ economy, have, want string }{
		{`{"xp": {"takedowns": 1.5}}`, ``, `"interface": 2`},
		{`{"xp": {"minions": 1.5}}`, `"interface": 2, `, `"interface": 3`},
		{`{"xp": {"takedowns": 1.5}}`, `"interface": 3, `, `"interface": 3`},
	} {
		d := strings.Replace(small, `"rules"`, c.have+`"economy": `+c.economy+`, "rules"`, 1)
		for _, f := range findings(r.ok("/api/check/my_mod", object{"doc": doc(d)})) {
			if strings.HasSuffix(f["rule"].(string), "interface") {
				t.Errorf("the check shows %v", f)
			}
		}
		v := r.ok("/api/save/my_mod", object{"doc": doc(d), "base": base})
		if base = v["sha256"]; !strings.Contains(r.read("my_mod"), c.want) {
			t.Errorf("%s: %s", c.economy, r.read("my_mod"))
		}
	}
	v := r.ok("/api/save/my_mod", object{"doc": doc(strings.Replace(small, `"rules"`, `"interface": 3, "rules"`, 1)), "base": base})
	if !strings.Contains(v["text"].(string), `"interface": 3`) {
		t.Error("the interface went down")
	}
}

// A5: what is no mod's id is refused in every call before a path is made of it.
func TestIDs(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	before := hashTree(t, r.c.Mods)
	body := object{"title": "X", "doc": doc(small), "base": "", "scripts": []string{"a"}}
	for _, id := range []string{"..", "a%2Fb", "a%5Cb", "CON", "con", "nul", "com1", "my_mod.", "My_Mod", "a", "mod_x", "x_mod_y", "my_mod%20", "c%3Ax",
		"my_mod%3Astream", strings.Repeat("a", 25)} {
		for _, call := range []string{"mod/%s", "check/%s", "save/%s", "copy/%s", "delete/%s", "draft/%s", "draft/%s/drop", "draft/%s/restore"} {
			path := "/api/" + fmt.Sprintf(call, id)
			b := any(body)
			if strings.HasPrefix(call, "mod/") {
				b = nil
			}
			if id == ".." { // the client and the server's routes clean it away: call the handler itself
				req := httptest.NewRequest("POST", "/api/check/x", strings.NewReader("{}"))
				req.SetPathValue("id", id)
				if _, err := checkedID(req.PathValue("id")); err == nil {
					t.Error("..")
				}
				continue
			}
			r.refused(path, b, 400, "id")
		}
	}
	for _, d := range []string{"..", "../my_mod-20261222-120000", "con-20261222-120000", "my_mod", "MY_MOD-20261222-120000", "my_mod-20261222-120000/x"} {
		r.refused("/api/undelete", object{"deleted": d}, 400, "id")
	}
	r.refused("/api/new", object{"title": "X", "from": "../quick_games"}, 404, "gone")
	r.refused("/api/mod/other", nil, 404, "gone")
	if ents, _ := os.ReadDir(filepath.Join(r.c.Data, "drafts")); len(ents) > 0 || hashTree(t, r.c.Mods) != before {
		t.Error("a refused call wrote")
	}
}

// R6: ids from titles.
func TestNewIDs(t *testing.T) {
	r := newRig(t, "", true)
	os.MkdirAll(filepath.Join(r.c.Mods, ".delivered"), 0o755)
	if err := moddist.WriteServer(r.c.Mods, moddist.LastServer{Server: "S", Mods: []moddist.Entry{{ID: "server_mod", Version: strings.Repeat("ab", 32)}}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ title, id string }{
		{"Quick Duels", "quick_duels"}, {"Quick  duels!", "quick_duels_2"}, {"Marc's Mod", "marcs_mod"}, {"\u0416\u0416", "mymod"},
		{"\u0416", "mymod_2"}, {"Con", "con_2"}, {"NUL", "nul_2"}, {"Mod X", "modx"}, {"A mod B", "amodb"}, {"X", "my_x"}, {"All", "all_2"},
		{"Server Mod", "servermod"}, {"My Mod", "my_mod"}, {"My Mod", "mymod_3"}, {"  Twenty four characters  ", "twenty_four_characters"},
		{"Aaaaaaaaaaaa bbbbbbbbbbb", "aaaaaaaaaaaa_bbbbbbbbbbb"}, {"Aaaaaaaaaaaa-bbbbbbbbbbb", "aaaaaaaaaaaa_bbbbbbbbb_2"},
	} {
		o := r.ok("/api/new", object{"title": c.title, "from": "empty"})
		if o["id"] != c.id {
			t.Errorf("%q: %v, want %s", c.title, o["id"], c.id)
		}
		if m := r.modOf(o["id"].(string)); m == nil || m["title"] != strings.TrimSpace(c.title) || m["reads"] != true || m["own"] != true {
			t.Errorf("%q: %v", c.title, m)
		}
	}
	for _, title := range []string{"", "   ", "a\nb", strings.Repeat("x", 25)} {
		r.refused("/api/new", object{"title": title, "from": "empty"}, 400, "title")
		r.refused("/api/copy/mymod", object{"title": title}, 400, "title")
	}
	// the title changes later, the id stays
	o := r.ok("/api/mod/modx", nil)
	r.ok("/api/save/modx", object{"doc": doc(strings.Replace(o["text"].(string), "Mod X", "Else", 1)), "base": o["sha256"]})
	if m := r.modOf("modx"); m["title"] != "Else" {
		t.Error(m)
	}
}

// A copy's id sorts after its original's, also where the format leaves no room behind it.
func TestCopyIDs(t *testing.T) {
	long := strings.Repeat("a", 24)
	for _, c := range []struct{ from, title, want string }{
		{"abc", "New One", "abc_new_one"}, {"abc", "Mod X", "abc_modx"}, {"abc", "\u0416", "abc_copy"},
		{"another_long_name", "The Unusual Chapter 2", "another_long_name_the_un"}, {strings.Repeat("a", 22), "Bc", strings.Repeat("a", 22) + "_b"},
		{"my_mod", "Second", "my_moe_2"}, {long, "Bc", strings.Repeat("a", 19) + "b_2"}, {strings.Repeat("z", 23) + "a", "Bc", ""}, {"zz", "All", "zz_all"},
	} {
		if id := copyID(c.from, c.title, map[string]bool{}); id != c.want || (id != "" && (id <= c.from || !validID(id))) {
			t.Errorf("%s, %q: %q, want %q", c.from, c.title, id, c.want)
		}
	}
	taken := map[string]bool{}
	for range 30 {
		id := copyID("abc", "New One", taken)
		if taken[id] || id <= "abc" || !validID(id) {
			t.Fatalf("%q", id)
		}
		taken[id] = true
	}
}

// R7: a deleted mod is in the folder the answer names and comes back whole, its draft too.
func TestDelete(t *testing.T) {
	r := newRig(t, "", true)
	id := r.put(filepath.Join(testMods, "tm_maps"))
	before := hashTree(t, filepath.Join(r.c.Mods, id))
	r.ok("/api/draft/"+id, object{"doc": doc(`{"title": "Draft"}`), "base": "x"})
	d := r.ok("/api/delete/"+id, object{})
	if !exists(filepath.Join(d["where"].(string), "maps", "TM_ModMap", "map.json")) || exists(filepath.Join(r.c.Mods, id)) ||
		filepath.Dir(d["where"].(string)) != filepath.Join(r.c.Data, "deleted") {
		t.Fatalf("%v", d)
	}
	if st := r.ok("/api/state", nil); len(st["mods"].([]any)) != 0 || len(st["drafts"].([]any)) != 0 {
		t.Errorf("after the delete: %v", st)
	}
	r.refused("/api/delete/"+id, object{}, 404, "gone")
	if o := r.ok("/api/undelete", object{"deleted": d["deleted"]}); o["id"] != id || hashTree(t, filepath.Join(r.c.Mods, id)) != before {
		t.Errorf("brought back: %v", o)
	}
	if o := r.ok("/api/mod/"+id, nil); o["draft"] == nil {
		t.Error("the draft didn't come back")
	}
	r.refused("/api/undelete", object{"deleted": d["deleted"]}, 404, "gone")
	// twice in a second, and a place that is taken
	a := r.ok("/api/delete/"+id, object{})
	r.put(filepath.Join(testMods, "tm_maps"))
	b := r.ok("/api/delete/"+id, object{})
	if a["deleted"] == b["deleted"] {
		t.Error(a, b)
	}
	r.put(filepath.Join(testMods, "tm_maps"))
	if msg := r.refused("/api/undelete", object{"deleted": a["deleted"]}, 409, "exists"); !strings.Contains(msg, a["where"].(string)) {
		t.Error(msg)
	}
}

// R8: a draft is given back at the next open, goes at a save or when it is thrown away, and stays when its mod is gone.
func TestDrafts(t *testing.T) {
	r := newRig(t, "", false)
	r.write("my_mod", small)
	base := r.ok("/api/mod/my_mod", nil)["sha256"]
	edit := strings.Replace(small, "900", "901", 1)
	if v := r.ok("/api/draft/my_mod", object{"doc": doc(small), "base": base}); v["draft"] != false {
		t.Error("a draft without a change")
	}
	r.ok("/api/draft/my_mod", object{"doc": doc(edit), "base": base})
	r.s.Close()
	r.start()
	if m := r.modOf("my_mod"); m["draft"] != true {
		t.Error(m)
	}
	o := r.ok("/api/mod/my_mod", nil)
	d := o["draft"].(object)
	if d["base"] != base || o["stale"] != nil || d["doc"].(object)["rules"].(object)["gold"].(object)["start"] != 901.0 || r.read("my_mod") != small {
		t.Errorf("%v", o)
	}
	r.write("my_mod", strings.Replace(small, "900", "5", 1))
	if o := r.ok("/api/mod/my_mod", nil); o["stale"] != true {
		t.Error("the draft of an older file isn't stale")
	}
	r.ok("/api/draft/my_mod/drop", object{})
	if o := r.ok("/api/mod/my_mod", nil); o["draft"] != nil {
		t.Error("the thrown away draft is back")
	}
	base = r.ok("/api/mod/my_mod", nil)["sha256"]
	r.ok("/api/draft/my_mod", object{"doc": doc(edit), "base": base})
	r.ok("/api/save/my_mod", object{"doc": doc(edit), "base": base})
	if m := r.modOf("my_mod"); m["draft"] != false {
		t.Error("the draft outlived the save")
	}
	// the mod is gone
	r.ok("/api/draft/my_mod", object{"doc": doc(strings.Replace(edit, "My Mod", "Lost", 1)), "base": base})
	if o := r.ok("/api/mod/my_mod", nil); o["stale"] != true { // another tab saved in between
		t.Error("a second tab's draft isn't stale")
	}
	r.refused("/api/draft/my_mod/restore", object{}, 409, "exists")
	os.RemoveAll(filepath.Join(r.c.Mods, "my_mod"))
	st := r.ok("/api/state", nil)
	if l := st["drafts"].([]any); len(l) != 1 || l[0].(object)["title"] != "Lost" {
		t.Fatalf("%v", l)
	}
	if v := r.ok("/api/draft/my_mod/restore", object{}); v["id"] != "my_mod" {
		t.Error(v)
	}
	if m := r.modOf("my_mod"); m["title"] != "Lost" || m["own"] != true || m["draft"] != false {
		t.Error(m)
	}
	r.refused("/api/draft/my_mod/restore", object{}, 404, "gone")
}

// R1: a check that waits holds up nothing else, and of several waiting ones of a mod only the newest runs.
func TestQueue(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	r.write("other", strings.Replace(small, "my_mod", "other", 1))
	r.ready()
	titled := func(t string) object { return object{"doc": doc(strings.Replace(small, "My Mod", t, 1))} }
	type answer struct {
		name string
		code int
		o    object
	}
	got := make(chan answer, 9)
	check := func(id, name string) {
		go func() {
			c, o := r.call("/api/check/"+id, titled(name))
			got <- answer{name, c, o}
		}()
	}
	check("my_mod", "wait")
	r.wait("the running check", func() bool { return strings.Contains(r.fakeLog(), "inspect wait") })
	for i, n := range []string{"one", "two", "three"} {
		check("my_mod", n)
		if i < 2 {
			r.wait(n, func() bool { r.s.comp.mu.Lock(); defer r.s.comp.mu.Unlock(); return len(r.s.comp.jobs) == 1 })
			time.Sleep(50 * time.Millisecond)
		}
	}
	for range 2 {
		if a := <-got; a.code != 409 || a.o["code"] != "superseded" {
			t.Errorf("%s: %d %v", a.name, a.code, a.o)
		}
	}
	check("other", "four")
	r.wait("two waiting", func() bool { r.s.comp.mu.Lock(); defer r.s.comp.mu.Unlock(); return len(r.s.comp.jobs) == 2 })
	start := time.Now()
	r.ok("/api/state", nil)
	r.ok("/api/mod/my_mod", nil)
	r.ok("/api/catalog", nil)
	r.ok("/api/draft/my_mod", titled("draft"))
	if d := time.Since(start); d > time.Second {
		t.Errorf("the other calls took %v", d)
	}
	os.WriteFile(filepath.Join(r.fake, "go"), nil, 0o644)
	for range 3 {
		if a := <-got; a.code != 200 || a.o["inspect"].(object)["title"] != a.name {
			t.Errorf("%s: %d %v", a.name, a.code, a.o)
		}
	}
	if l := r.fakeLog(); strings.Contains(l, "one") || strings.Contains(l, "two") || strings.Index(l, "inspect three") > strings.Index(l, "inspect four") {
		t.Error(l)
	}
}

func (r *rig) fakeLog() string {
	b, _ := os.ReadFile(filepath.Join(r.fake, "log"))
	return string(b)
}

// A6: the compiler dies in the middle: that call fails with a sentence, the next one works.
func TestCompilerDies(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	r.ready()
	r.refused("/api/check/my_mod", object{"doc": doc(strings.Replace(small, "My Mod", "die", 1))}, 503, "compiler")
	r.ok("/api/check/my_mod", object{})
	// killed from outside
	r.s.comp.mu.Lock()
	p := r.s.comp.p
	r.s.comp.mu.Unlock()
	p.cmd.Process.Kill()
	<-p.dead
	r.ok("/api/check/my_mod", object{})
	if n := strings.Count(r.fakeLog(), "start"); n != 3 {
		t.Errorf("%d starts", n)
	}
}

// A6: the editor closes while a check runs and one waits: both are answered, no process and no scratch folder stays.
func TestClose(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	r.write("other", strings.Replace(small, "my_mod", "other", 1))
	dead := filepath.Join(r.c.Data, "work", "4000000") // no such process
	os.MkdirAll(dead, 0o755)
	r.s.Close()
	r.start()
	if exists(dead) {
		t.Error("the dead process's scratch folder is still there")
	}
	r.ready()
	r.s.comp.mu.Lock()
	p := r.s.comp.p
	r.s.comp.mu.Unlock()
	got := make(chan int, 2)
	for _, id := range []string{"my_mod", "other"} {
		go func() {
			c, _ := r.call("/api/check/"+id, object{"doc": doc(strings.Replace(small, "My Mod", "wait", 1))})
			got <- c
		}()
		r.wait("a check", func() bool { return strings.Contains(r.fakeLog(), "inspect wait") })
	}
	r.wait("a waiting check", func() bool { r.s.comp.mu.Lock(); defer r.s.comp.mu.Unlock(); return len(r.s.comp.jobs) == 1 })
	start := time.Now()
	r.s.Close()
	if d := time.Since(start); d > endTimeout+2*time.Second {
		t.Errorf("the end took %v", d)
	}
	for range 2 {
		if c := <-got; c != 503 {
			t.Error(c)
		}
	}
	if !p.gone() || running(p.cmd.Process.Pid) {
		t.Error("the compiler still runs")
	}
	if exists(filepath.Join(r.c.Data, "work")) || exists(filepath.Join(r.c.Mods, stageDir)) {
		t.Error("the scratch folder is still there")
	}
	r.refused("/api/check/my_mod", object{}, 503, "compiler")
}

// R1: without a copy the state says what to do; the copy that is set up meanwhile is found, and so is a later change.
func TestCopyAppears(t *testing.T) {
	r := newRig(t, "", true)
	r.s.Close()
	copy := r.c.Copy
	r.c.Copy = copy + "2"
	r.start()
	r.write("my_mod", small)
	r.wait("off", func() bool {
		c := r.ok("/api/state", nil)["compiler"].(object)
		return c["state"] == compilerOff && c["message"] == msgNoCopy
	})
	r.refused("/api/check/my_mod", object{}, 503, "compiler")
	r.refused("/api/catalog", nil, 503, "compiler")
	if err := os.Rename(copy, r.c.Copy); err != nil {
		t.Fatal(err)
	}
	r.ready()
	r.ok("/api/catalog", nil)
	n := strings.Count(r.fakeLog(), "start")
	os.WriteFile(filepath.Join(r.c.Copy, filepath.FromSlash(mapmm.Rel)), []byte("the setup's"), 0o644)
	r.ok("/api/check/my_mod", object{})
	r.ok("/api/check/my_mod", object{})
	if m := strings.Count(r.fakeLog(), "start"); m != n+1 {
		t.Errorf("%d starts, then %d", n, m)
	}
}

// A mod's folder with a link in it is listed but neither opened nor copied nor followed.
func TestLinks(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	link, to := filepath.Join(r.c.Mods, "my_mod", "maps"), t.TempDir()
	makeLink(t, to, link)
	r.refused("/api/mod/my_mod", nil, 422, "link")
	r.refused("/api/folder/my_mod", nil, 422, "link")
	r.refused("/api/check/my_mod", object{}, 422, "link")
	r.refused("/api/copy/my_mod", object{"title": "X"}, 422, "link")
}

func makeLink(t *testing.T, to, link string) {
	t.Helper()
	if err := os.Symlink(to, link); err != nil { // Windows without the right to: a junction needs none
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, to).CombinedOutput(); err != nil {
			t.Skipf("no links here: %v %s", err, out)
		}
	}
}

// A link behind more files than a mod may have is refused like any other: nothing reads the folder it leads to.
func TestLinksBehindManyFiles(t *testing.T) {
	r := newRig(t, "", true)
	r.write("my_mod", small)
	dir := filepath.Join(r.c.Mods, "my_mod")
	for i := range modc.MaxPackageFiles + 8 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("a%03d.txt", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.ok("/api/folder/my_mod", nil) // too many files alone are the compiler's to tell
	makeLink(t, filepath.Join(testMods, "tm_maps", "maps"), filepath.Join(dir, "maps"))
	if m := r.modOf("my_mod"); m["maps"] == true {
		t.Error("the list followed the link")
	}
	r.refused("/api/mod/my_mod", nil, 422, "link")
	r.refused("/api/folder/my_mod", nil, 422, "link")
	r.refused("/api/check/my_mod", object{}, 422, "link")
	r.refused("/api/copy/my_mod", object{"title": "X"}, 422, "link")
	was := otherDisk
	defer func() { otherDisk = was }()
	otherDisk = func(string, string) bool { return true } // a delete that has to copy
	r.refused("/api/delete/my_mod", object{}, 422, "link")
	if !exists(filepath.Join(dir, "mod.json")) {
		t.Error("the mod is gone")
	}
}

// The page's one question about a mod's folder: the maps a mod can name, its own ones and its picture (MODED5).
func TestFolder(t *testing.T) {
	r := newRig(t, "", true)
	id := r.put(filepath.Join(testMods, "tm_maps"))
	names := func(v any) string {
		var out []string
		for _, m := range v.([]any) {
			m := m.(object)
			out = append(out, fmt.Sprint(m["tag"], "/", m["name"], "/", m["display"]))
		}
		return strings.Join(out, " ")
	}
	const game = "sm/SM_Map_v5/The Dawngate mm/MM_Map_v3/Anshavar Pass"
	f := r.ok("/api/folder/"+id, nil)
	if names(f["maps"]) != game || names(f["own"]) != "tmmod/TM_ModMap/Mod Map" || f["card"] != nil {
		t.Errorf("%v", f)
	}
	// a package beside the mods folder, and one the server would leave out
	maps := filepath.Join(filepath.Dir(r.c.Mods), "maps")
	if err := os.CopyFS(filepath.Join(maps, "TM_ModMap"), os.DirFS(filepath.Join(testMods, "tm_maps", "maps", "TM_ModMap"))); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(maps, "Broken"), 0o755)
	os.WriteFile(filepath.Join(maps, "Broken", "map.json"), []byte("{"), 0o644)
	r.write("my_mod", small)
	if f = r.ok("/api/folder/my_mod", nil); names(f["maps"]) != game+" tmmod/TM_ModMap/Mod Map" || names(f["own"]) != "" {
		t.Errorf("%v", f)
	}
	// the picture: only what the format takes
	file := filepath.Join(r.c.Mods, "my_mod", "card.png")
	var b bytes.Buffer
	picture := func(side int) []byte {
		b.Reset()
		png.Encode(&b, image.NewGray(image.Rect(0, 0, side, side)))
		return slices.Clone(b.Bytes())
	}
	for what, x := range map[string]struct {
		b    []byte
		want bool
	}{"a picture": {picture(64), true}, "a small one": {picture(63), false}, "no picture": {[]byte("<svg/>"), false},
		"a large file": {append(picture(64), make([]byte, modc.MaxCardBytes)...), false}} {
		os.WriteFile(file, x.b, 0o644)
		got, _ := r.ok("/api/folder/my_mod", nil)["card"].(string)
		if x.want != (got == "data:image/png;base64,"+base64.StdEncoding.EncodeToString(x.b)) || !x.want && got != "" {
			t.Errorf("%s: %.60s", what, got)
		}
	}
	os.Remove(file)
	os.Mkdir(file, 0o755)
	if f := r.ok("/api/folder/my_mod", nil); f["card"] != nil {
		t.Error("a folder")
	}
	r.refused("/api/folder/nobody", nil, 404, "gone")
}

// The files of a mod are copied where a hard link can't be made, and a changed one is taken anew.
func TestScratchCopies(t *testing.T) {
	r := newRig(t, "", false)
	id := r.put(filepath.Join(testMods, "tm_maps"))
	linkFile = func(string, string) error { return os.ErrInvalid }
	defer func() { linkFile = os.Link }()
	in := filepath.Join(r.s.scratch.dir, "check", id, "maps", "TM_ModMap", "map.json")
	own := filepath.Join(r.c.Mods, id, "maps", "TM_ModMap", "map.json")
	r.ok("/api/check/"+id, object{})
	if os.SameFile(stat(t, in), stat(t, own)) {
		t.Error("a link")
	}
	b, _ := os.ReadFile(own)
	os.WriteFile(own, append(b, '\n'), 0o644)
	r.ok("/api/check/"+id, object{})
	if stat(t, in).Size() != stat(t, own).Size() {
		t.Error("the changed map isn't in the check")
	}
}

// R9: pictures only from the art folder, and the launcher's backdrop when it has one.
func TestArt(t *testing.T) {
	r := newRig(t, "", true)
	get := func(path string) (int, string, string) {
		res, err := http.Get(r.url + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Type"), string(b)
	}
	r.wait("the pictures", func() bool { return r.ok("/api/state", nil)["art"].(object)["ready"] == true })
	os.MkdirAll(filepath.Join(r.c.Data, "art", "shapers"), 0o755)
	os.WriteFile(filepath.Join(r.c.Data, "art", "shapers", "alpha.png"), []byte("png"), 0o644)
	os.WriteFile(filepath.Join(r.c.Data, "secret.png"), []byte("no"), 0o644)
	if c, typ, b := get("/art/shapers/alpha.png"); c != 200 || typ != "image/png" || b != "png" {
		t.Error(c, typ, b)
	}
	for _, p := range []string{"/art/shapers/beta.png", "/art/art.json", "/art/..%2Fsecret.png", "/art/%2e%2e%5csecret.png", "/art/backdrop.jpg", "/art/shapers"} {
		if c, _, b := get(p); c != 404 || b == "no" {
			t.Errorf("%s: %d", p, c)
		}
	}
	os.MkdirAll(r.c.Art, 0o755)
	os.WriteFile(filepath.Join(r.c.Art, "backdrop.jpg"), []byte("jpg"), 0o644)
	os.WriteFile(filepath.Join(r.c.Art, "art.json"), []byte(`{"format": 0}`), 0o644)
	if c, _, _ := get("/art/backdrop.jpg"); c != 404 {
		t.Error("a backdrop the launcher doesn't use")
	}
}
