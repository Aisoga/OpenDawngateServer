package modedit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"dawngate/server/internal/mapedit/textjson"
	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup/modc"
)

// stageDir is a dot folder in the mods folder (the setup, the launcher and the delivery skip those) in which a new
// mod and a save are written before their rename. It is there only while one of them is under way.
const stageDir = ".mod-editor"

// modInfo is one mod of the state.
type modInfo struct {
	ID          string    `json:"id"` // its folder's name
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Own         bool      `json:"own"`              // the player's; false: a server's, only to look at and to copy
	Server      string    `json:"server,omitempty"` // whose
	Changed     time.Time `json:"changed"`          // mod.json's
	Reads       bool      `json:"reads"`            // false: it can't be opened, problem says why
	Problem     string    `json:"problem,omitempty"`
	Maps        bool      `json:"maps"`
	Skins       bool      `json:"skins"`
	Draft       bool      `json:"draft"` // unsaved work is kept
}

func isPlain(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode().IsRegular()
}

// holdsFolders tells whether a folder has folders; a link to one isn't followed.
func holdsFolders(p string) bool {
	if st, err := os.Lstat(p); err != nil || !st.IsDir() {
		return false
	}
	ents, _ := os.ReadDir(p)
	return slices.ContainsFunc(ents, func(e os.DirEntry) bool { return e.IsDir() })
}

// mods lists the mods folder: every folder with a mod.json, sorted by title. The setup skips the others too.
func (s *Server) mods(drafts []draftInfo) []modInfo {
	out := []modInfo{}
	ents, _ := os.ReadDir(s.c.Mods)
	for _, e := range ents {
		id := e.Name()
		dir := s.modDir(id)
		file := filepath.Join(dir, modc.FileName)
		st, err := os.Lstat(file)
		if !e.IsDir() || strings.HasPrefix(id, ".") || err != nil || !st.Mode().IsRegular() {
			continue
		}
		m := modInfo{ID: id, Title: id, Own: true, Changed: st.ModTime().UTC(), Maps: holdsFolders(filepath.Join(dir, modc.MapsDir)),
			Skins: holdsFolders(filepath.Join(dir, modc.SkinsDir))}
		if !validID(id) {
			m.Problem = fmt.Sprintf("The folder %q can't be a mod's: its name needs 2 to %d small letters, digits or _.", id, modc.MaxIDLen)
			out = append(out, m)
			continue
		}
		if d, ok := moddist.Delivered(s.c.Mods, id); ok {
			m.Own, m.Server = false, d.Server
		}
		m.Draft = slices.ContainsFunc(drafts, func(d draftInfo) bool { return d.ID == id })
		l := s.label(file, st)
		if l.title != "" {
			m.Title = l.title
		}
		m.Description, m.Problem, m.Reads = l.description, l.problem, l.problem == ""
		out = append(out, m)
	}
	slices.SortStableFunc(out, func(a, b modInfo) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	return out
}

// labels remembers what the list shows of a mod.json while its size and time stay: the page asks for the state every
// second or so, and reading ten large mods takes 20 ms.
type labels struct {
	mu sync.Mutex
	m  map[string]label
}

type label struct {
	size                        int64
	time                        time.Time
	title, description, problem string
}

func (s *Server) label(file string, st os.FileInfo) label {
	s.labels.mu.Lock()
	l, ok := s.labels.m[file]
	s.labels.mu.Unlock()
	if ok && l.size == st.Size() && l.time.Equal(st.ModTime()) {
		return l
	}
	b, err := readModFile(file)
	if err != nil {
		return label{problem: fileSentence(err)}
	}
	var names struct{ Title, Description string }
	json.Unmarshal(b, &names) // as far as it goes, for a file with a mistake
	problem, cause := readProblemCause(b)
	if cause != nil {
		s.c.Logf("the mod editor: %s: %v", file, cause)
	}
	l = label{st.Size(), st.ModTime(), names.Title, names.Description, problem}
	s.labels.mu.Lock()
	if s.labels.m == nil {
		s.labels.m = map[string]label{}
	}
	s.labels.m[file] = l
	s.labels.mu.Unlock()
	return l
}

// readModFile reads a mod.json, no more than one byte past the format's limit.
func readModFile(file string) ([]byte, error) {
	if st, err := os.Stat(file); err != nil {
		return nil, err
	} else if st.Size() > modc.MaxJSONBytes {
		return make([]byte, modc.MaxJSONBytes+1), nil // readProblem says it
	}
	return os.ReadFile(file)
}

var unknownMember = regexp.MustCompile(`unknown field "(.*)"`)

// textLine is the line in an error of textjson.
var textLine = regexp.MustCompile(`JSON line (\d+)`)

// Unreadable says why a mod's mod.json can't be read, as the editor says it ("" when it can): the launcher's row of the
// mod says the same.
func Unreadable(modDir string) string {
	b, err := readModFile(filepath.Join(modDir, modc.FileName))
	if err != nil {
		return fileSentence(err)
	}
	return readProblem(b)
}

// readProblem says why a mod.json can't be read as format 1 ("" when it can).
func readProblem(b []byte) string {
	p, _ := readProblemCause(b)
	return p
}

// readProblemCause is readProblem with the parser's own words, for the log.
func readProblemCause(b []byte) (string, error) {
	if len(b) > modc.MaxJSONBytes {
		return "Its mod.json is larger than 1 MB.", nil
	}
	m, err := modc.Parse(b)
	root, terr := textjson.Parse(bytes.TrimRight(b, " \t\r\n"))
	if terr != nil {
		n := "1"
		if l := textLine.FindStringSubmatch(terr.Error()); l != nil {
			n = l[1]
		}
		return fmt.Sprintf("Its mod.json is cut off or has a typing mistake near line %s.", n), errors.Join(err, terr)
	}
	near := func(at int) string {
		return fmt.Sprintf("near line %d", 1+bytes.Count(b[:max(0, min(at, len(b)))], []byte{'\n'}))
	}
	var typ *json.UnmarshalTypeError
	switch {
	case err == nil && (m.Format == nil || *m.Format != modc.Format):
		return "It is made for another version of the mod format.", nil
	case err == nil:
		return "", nil
	case errors.As(err, &typ):
		what := "something else"
		switch typ.Type.Kind() {
		case reflect.Int:
			what = "a whole number"
		case reflect.Float64:
			what = "a number"
		case reflect.String:
			what = "a text"
		case reflect.Bool:
			what = "true or false"
		case reflect.Slice:
			what = "a list"
		case reflect.Struct, reflect.Map:
			what = "a group in { }"
		}
		return fmt.Sprintf("Its mod.json has a mistake %s: %s belongs there.", near(int(typ.Offset)), what), err
	}
	if u := unknownMember.FindStringSubmatch(err.Error()); u != nil {
		where := ""
		if at := unknownAt(root, reflect.TypeOf(modc.Mod{}), u[1]); at > 0 {
			where = " " + near(at)
		}
		return fmt.Sprintf("Its mod.json has a word%s that this version doesn't know: %q.", where, u[1]), err
	}
	// the two members that read themselves (modc.MapSet, modc.Selector) tell no place
	if n := root.Member("maps"); n != nil && n.Kind != 's' && !listOf(n, 's') {
		return fmt.Sprintf("Its mod.json has a mistake %s: a list of maps belongs there.", near(n.Start)), err
	}
	if s := root.Member("shapers"); s != nil {
		if e := s.Member("edits"); e != nil {
			for _, x := range e.Elems {
				if n := x.Member("shapers"); n != nil && n.Kind != 's' && !listOf(n, 's') {
					return fmt.Sprintf("Its mod.json has a mistake %s: a list of shapers belongs there.", near(n.Start)), err
				}
			}
		}
	}
	return "Its mod.json has a mistake.", err
}

// listOf tells whether a value is a list of values of one kind.
func listOf(n *textjson.Node, kind byte) bool {
	return n.Kind == 'a' && !slices.ContainsFunc(n.Elems, func(e *textjson.Node) bool { return e.Kind != kind })
}

// unknownAt is where a member of this name stands that the format doesn't have there, the first the format's reader
// meets: t is what it reads the value into. 0: there is none.
func unknownAt(n *textjson.Node, t reflect.Type, name string) int {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(reflect.TypeFor[json.Unmarshaler]()) {
		return 0 // it reads itself, and takes any word
	}
	switch t.Kind() {
	case reflect.Struct:
		for i, k := range n.Keys {
			f, known := memberType(t, k)
			if !known {
				if k == name {
					return n.KeyStart[i]
				}
				continue
			}
			if at := unknownAt(n.Vals[i], f, name); at > 0 {
				return at
			}
		}
	case reflect.Map:
		for _, v := range n.Vals {
			if at := unknownAt(v, t.Elem(), name); at > 0 {
				return at
			}
		}
	case reflect.Slice, reflect.Array:
		for _, e := range n.Elems {
			if at := unknownAt(e, t.Elem(), name); at > 0 {
				return at
			}
		}
	}
	return 0
}

// memberType is what encoding/json reads the member k of a struct into: by its tag, whatever the case.
func memberType(t reflect.Type, k string) (reflect.Type, bool) {
	for i := range t.NumField() {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && tag == "" {
			in := f.Type
			if in.Kind() == reflect.Pointer {
				in = in.Elem()
			}
			if in.Kind() == reflect.Struct {
				if m, ok := memberType(in, k); ok {
					return m, true
				}
				continue
			}
		}
		if tag == "-" || !f.IsExported() {
			continue
		}
		if tag == "" {
			tag = f.Name
		}
		if strings.EqualFold(tag, k) {
			return f.Type, true
		}
	}
	return nil, false
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// mod is a call's {id} with its folder and its mod.json.
func (s *Server) mod(r *http.Request) (id string, file []byte, err error) {
	if id, err = checkedID(r.PathValue("id")); err != nil {
		return "", nil, err
	}
	file, err = s.readMod(id)
	return id, file, err
}

func (s *Server) readMod(id string) ([]byte, error) {
	dir := s.modDir(id)
	st, err := os.Lstat(dir)
	if err != nil || !isPlain(filepath.Join(dir, modc.FileName)) {
		return nil, refuse(404, "gone", "This mod isn't in the mods folder any more.")
	}
	if !st.IsDir() {
		return nil, errLink
	}
	return readModFile(filepath.Join(dir, modc.FileName))
}

// What own reads with; a test makes them fail.
var (
	folderPackage = moddist.FolderPackage
	readMarker    = os.ReadFile
)

// own refuses a server's mod. It is asked before anything of a mod is changed and hashes the folder anew:
// moddist.Delivered remembers a folder's hash while its files' names, sizes and times stay.
// Only a difference it has seen makes such a mod the player's; what it can't read leaves it the server's.
func (s *Server) own(id string) error {
	b, err := readMarker(moddist.MarkerPath(s.c.Mods, id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unread := func(who string, err error) error {
		s.c.Logf("the mod editor: is %s still the server's? %v", id, err)
		return refuse(403, "server", "This mod came from %s, and its files can't be read right now, so nothing was changed. "+
			"Close the programs that have them open and try it again.", who)
	}
	if err != nil {
		return unread("a server", err)
	}
	m, err := moddist.ParseMarker(b)
	if err != nil || m.ID != id {
		return nil // no record for Start-Client either
	}
	p, err := folderPackage(s.modDir(id), id)
	if err != nil && !readingError(err) {
		return nil // files no delivery brings: the player changed it
	}
	var h [32]byte
	if err == nil {
		h, _, err = p.Hash()
	}
	if err != nil {
		return unread("the server "+m.Server, err)
	}
	if h != m.Package {
		return nil
	}
	return refuse(403, "server", "This mod came from the server %s, so it can only be looked at. Make your own copy to change it.", m.Server)
}

// readingError says whether an error is the file system's, and not a finding about what it read.
func readingError(err error) bool {
	var p *fs.PathError
	var l *os.LinkError
	var c *os.SyscallError
	var n syscall.Errno
	return errors.As(err, &p) || errors.As(err, &l) || errors.As(err, &c) || errors.As(err, &n)
}

// openedMod is GET /api/mod/{id}.
type openedMod struct {
	ID      string `json:"id"`
	Own     bool   `json:"own"`
	Server  string `json:"server,omitempty"`
	Text    string `json:"text"`   // mod.json as it is
	SHA256  string `json:"sha256"` // of its bytes: a save's and a draft's base
	Problem string `json:"problem,omitempty"`
	Draft   *draft `json:"draft,omitempty"`
	// Stale: mod.json changed since the draft was begun
	Stale bool `json:"stale,omitempty"`
}

func (s *Server) open(r *http.Request) (any, error) {
	id, b, err := s.mod(r)
	if err != nil {
		return nil, err
	}
	if _, err := listFolder(s.modDir(id)); err != nil {
		return nil, err
	}
	o := openedMod{ID: id, Own: true, Text: string(b), SHA256: sum(b), Problem: readProblem(b)}
	if len(b) > modc.MaxJSONBytes {
		o.Text = ""
	}
	if d, ok := moddist.Delivered(s.c.Mods, id); ok {
		o.Own, o.Server = false, d.Server
		return o, nil
	}
	if d := s.readDraft(id); d != nil {
		o.Draft, o.Stale = d, d.Base != o.SHA256
	}
	return o, nil
}

// vetted is what the rules alone say about a document.
type vetted struct {
	text     []byte // with the interface it needs
	findings []modc.Finding
}

// vet runs the rules on doc alone and raises its "interface" until the compiler no longer asks for a higher one
// (its rule mod.needs-interface decides, whatever block or member asks for it). It never lowers it.
func (s *Server) vet(p *process, id string, doc []byte) (vetted, error) {
	v := vetted{text: doc}
	for {
		dir, err := s.scratch.vet(id, v.text)
		if err != nil {
			return v, err
		}
		b, err := p.ask(request{Cmd: "check", Mod: dir})
		if err != nil {
			return v, err
		}
		var r modc.Report
		if err := json.Unmarshal(s.scratch.clean(b, id), &r); err != nil {
			return v, err
		}
		v.findings = r.Findings
		if !slices.ContainsFunc(r.Findings, func(f modc.Finding) bool { return f.Rule == modc.RuleNeedsInterface }) {
			return v, nil
		}
		root, err := textjson.Parse(v.text)
		if err != nil {
			return v, nil
		}
		have := 1
		if n := root.Member("interface"); n != nil && n.Kind == 'n' {
			have = int(n.Num)
		}
		if have >= p.version.Interface {
			return v, nil
		}
		if v.text, err = textjson.SetMembers(v.text, map[string]string{"interface": fmt.Sprint(have + 1)}, []string{"interface"}); err != nil {
			return v, err
		}
	}
}

// unreadable is the refusal of a document that isn't a mod of format 1 (nil: it is one, with or without mistakes).
func (v vetted) unreadable() error {
	for _, f := range v.findings {
		if f.Rule == modc.RuleJSON || f.Rule == modc.RuleFormat {
			return refuse(422, "unreadable", "This can't be saved as a mod: %s.", strings.TrimSuffix(f.Message, "."))
		}
	}
	return nil
}

// checked is POST /api/check/{id}: the compiler's own answers (docs: modc inspect, modc tooltip).
type checked struct {
	Inspect  json.RawMessage `json:"inspect"`
	Tooltips json.RawMessage `json:"tooltips,omitempty"`
}

func (s *Server) check(r *http.Request) (any, error) {
	q, err := body[struct {
		Doc     json.RawMessage `json:"doc"` // left out: mod.json as it is on the disk
		Scripts []string        `json:"scripts"`
	}](r)
	if err != nil {
		return nil, err
	}
	id, doc, err := s.mod(r)
	if err != nil {
		return nil, err
	}
	if q.Doc != nil {
		doc = q.Doc
	}
	v, err := s.comp.run(r.Context(), "check "+id, false, func(p *process) (any, error) {
		v, err := s.vet(p, id, doc)
		if err != nil {
			return nil, err
		}
		dir, err := s.scratch.put(id, s.modDir(id), v.text)
		if err != nil {
			return nil, err
		}
		var c checked
		if c.Inspect, err = p.ask(request{Cmd: "inspect", Mod: dir}); err != nil {
			return nil, err
		}
		if c.Inspect, err = aboutTheMod(s.scratch.clean(c.Inspect, id)); err != nil {
			return nil, err
		}
		if len(q.Scripts) > 0 {
			c.Tooltips, err = p.ask(request{Cmd: "tooltip", Mod: dir, Scripts: q.Scripts})
		}
		return c, err
	})
	if err != nil {
		return nil, s.comp.failed(err)
	}
	return v, nil
}

// aboutTheMod is inspect's answer without the warnings that name no place in the document but one of the game's own
// scripts (abilities.outside-reference: "condition_..., which no shaper reaches, names ..."). Every mod with other rank
// counts gets the same five, and no edit makes them go.
func aboutTheMod(inspect []byte) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	var fs []modc.Finding
	if err := json.Unmarshal(inspect, &m); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(m["findings"], &fs); err != nil {
		return nil, err
	}
	n := len(fs)
	fs = slices.DeleteFunc(fs, func(f modc.Finding) bool {
		return f.Rule == modc.RuleOutsideReference && f.Severity == modc.Warning
	})
	if len(fs) == n {
		return inspect, nil
	}
	var err error
	if m["findings"], err = json.Marshal(fs); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

// askVet is vet as a job of its own, before the waiting checks.
func (s *Server) askVet(r *http.Request, id string, doc []byte) (vetted, error) {
	v, err := s.comp.run(r.Context(), "", true, func(p *process) (any, error) { return s.vet(p, id, doc) })
	if err != nil {
		return vetted{}, s.comp.failed(err)
	}
	return v.(vetted), nil
}

// saved is POST /api/save/{id}.
type saved struct {
	Written bool   `json:"written"` // false: nothing had changed
	SHA256  string `json:"sha256"`  // the next save's base
	Text    string `json:"text"`    // mod.json as it is now
}

// sameMember says whether two documents have the same value (or none) for a member.
func sameMember(a, b *textjson.Node, key string) bool {
	x, y := a.Member(key), b.Member(key)
	return (x == nil) == (y == nil) && (x == nil || textjson.Equal(x, y))
}

// merged is doc in file's layout, or why it can't be.
func merged(file, doc []byte) ([]byte, error) {
	if p := readProblem(file); p != "" {
		return nil, refuse(422, "unreadable", "The mod on the disk can't be read, so nothing was saved. %s", p)
	}
	a, err := textjson.Parse(file)
	if err != nil {
		return nil, err
	}
	b, err := textjson.Parse(doc)
	if err != nil || b.Kind != 'o' {
		return nil, refuse(400, "request", "The editor's page sent something its backend doesn't understand.")
	}
	if !sameMember(a, b, "id") || !sameMember(a, b, "format") {
		return nil, refuse(400, "request", "The editor's page changed what it may not: the mod's id or its format.")
	}
	return textjson.Merge(file, doc)
}

func changedOnDisk() error {
	return refuse(409, "changed", "This mod was changed outside the editor since you opened it.")
}

func (s *Server) save(r *http.Request) (any, error) {
	q, err := body[struct {
		Doc       json.RawMessage `json:"doc"`
		Base      string          `json:"base"`
		Overwrite bool            `json:"overwrite"`
	}](r)
	if err != nil {
		return nil, err
	}
	id, err := checkedID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	sent, end := s.draftsFrom(id)
	defer end()
	file, err := s.readMod(id)
	if err != nil {
		return nil, err
	}
	if err := s.own(id); err != nil {
		return nil, err
	}
	if sum(file) != q.Base && !q.Overwrite {
		return nil, changedOnDisk()
	}
	text, err := merged(file, q.Doc)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(text, file) {
		v, err := s.askVet(r, id, text)
		if err == nil {
			err = v.unreadable()
		}
		if err != nil {
			return nil, err
		}
		text = v.text
	}
	s.files.Lock()
	defer s.files.Unlock()
	// the compiler took a moment: is it still the same file, and still the player's?
	if err := s.own(id); err != nil {
		return nil, err
	}
	if b, err := s.readMod(id); err != nil {
		return nil, err
	} else if !bytes.Equal(b, file) {
		return nil, changedOnDisk()
	}
	written := !bytes.Equal(text, file) || modFileName(s.modDir(id)) != modc.FileName // the rename spells it right
	if written {
		if err := s.writeFile(filepath.Join(s.modDir(id), modc.FileName), text); err != nil {
			return nil, err
		}
	}
	s.settleDraft(id, sent, text, q.Doc)
	return saved{written, sum(text), string(text)}, nil
}

// The steps of a save and a move; a test stops them there.
var (
	rename    = os.Rename
	removeAll = os.RemoveAll
	otherDisk = func(a, b string) bool { return filepath.VolumeName(a) != filepath.VolumeName(b) }
)

// writeFile replaces a file in one step: the bytes in a file of the stage, then a rename.
func (s *Server) writeFile(file string, b []byte) error {
	if err := os.MkdirAll(s.stage, 0o755); err != nil {
		return err
	}
	defer s.clearStage()
	tmp := filepath.Join(s.stage, filepath.Base(file))
	if err := writeSynced(tmp, b); err != nil {
		return err
	}
	return rename(tmp, file)
}

func writeSynced(file string, b []byte) error { return writeNew(file, b, true) }

func (s *Server) clearStage() {
	os.RemoveAll(s.stage)
	os.Remove(filepath.Dir(s.stage)) // another editor's stage keeps it
}

// made is the answer of the calls that make a mod.
type made struct {
	ID   string `json:"id"`
	Note string `json:"note,omitempty"` // a sentence for the player
}

// add puts a new mod into the mods folder in one step: fill writes its files into a folder of the stage. The caller
// holds s.files and found the id free.
func (s *Server) add(id string, fill func(dir string) error) error {
	dir := filepath.Join(s.stage, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	defer s.clearStage()
	if err := fill(dir); err != nil {
		return err
	}
	return rename(dir, s.modDir(id))
}

// marshal is json.Marshal with "&" and "<" as they are.
func marshal(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return nil
	}
	return bytes.TrimSpace(b.Bytes())
}

func quoted(v string) string { return string(marshal(v)) }

const emptyMod = "{\n  \"format\": 1,\n  \"id\": \"\",\n  \"title\": \"\"\n}\n"

func (s *Server) newMod(r *http.Request) (any, error) {
	q, err := body[struct{ Title, From string }](r)
	if err != nil {
		return nil, err
	}
	title, err := checkTitle(q.Title)
	if err != nil {
		return nil, err
	}
	text := []byte(emptyMod)
	if q.From != fromEmpty {
		if text, err = s.templateText(q.From); err != nil {
			return nil, err
		}
	}
	s.files.Lock()
	defer s.files.Unlock()
	id := newID(title, s.taken())
	if text, err = textjson.SetMembers(text, map[string]string{"id": quoted(id), "title": quoted(title)}, []string{"id", "title"}); err != nil {
		return nil, err
	}
	return made{ID: id}, s.add(id, func(dir string) error { return writeSynced(filepath.Join(dir, modc.FileName), text) })
}

func (s *Server) copyMod(r *http.Request) (any, error) {
	q, err := body[struct{ Title string }](r)
	if err != nil {
		return nil, err
	}
	title, err := checkTitle(q.Title)
	if err != nil {
		return nil, err
	}
	from, text, err := s.mod(r)
	if err != nil {
		return nil, err
	}
	if p := readProblem(text); p != "" {
		return nil, refuse(422, "unreadable", "This mod can't be copied. %s", p)
	}
	root, err := textjson.Parse(text)
	if err != nil {
		return nil, err
	}
	src := s.modDir(from)
	list, err := listFolder(src)
	if err != nil {
		return nil, err
	}
	s.files.Lock()
	defer s.files.Unlock()
	id := copyID(from, title, s.taken())
	if id == "" {
		return nil, refuse(409, "id", "This mod can't be copied: no name is left for its folder.")
	}
	set := map[string]string{"id": quoted(id), "title": quoted(title)}
	if root.Member("description") != nil {
		set["description"] = `""`
	}
	if text, err = textjson.SetMembers(text, set, []string{"id", "title"}); err != nil {
		return nil, err
	}
	m := made{ID: id}
	err = s.add(id, func(dir string) error {
		var size int64
		for _, f := range list {
			top, rest, inside := strings.Cut(f.rel, "/")
			switch { // in the format's spelling
			case isName(top, modc.CardName) && !inside && !f.dir:
				top = modc.CardName
			case isName(top, modc.MapsDir) && (inside || f.dir):
				top = modc.MapsDir
			case isName(top, modc.SkinsDir) && (inside || f.dir):
				top = modc.SkinsDir
			default:
				continue // nothing a mod knows
			}
			to := filepath.Join(dir, top, filepath.FromSlash(rest))
			if f.dir {
				if err := os.Mkdir(to, 0o755); err != nil {
					return err
				}
				continue
			}
			if size += f.size; size > modc.MaxPackageBytes || len(list) > modc.MaxPackageFiles {
				return errTooBig
			}
			if err := copyFile(filepath.Join(src, filepath.FromSlash(f.rel)), to); err != nil {
				return err
			}
		}
		return writeSynced(filepath.Join(dir, modc.FileName), text)
	})
	if err != nil {
		return nil, err
	}
	if holdsFolders(filepath.Join(src, modc.MapsDir)) {
		of := from
		if t := root.Member("title"); t != nil && t.Str != "" {
			of = t.Str
		}
		m.Note = fmt.Sprintf("This copy brings the same maps as \"%s\", and a game can hold them only once: the copy can be "+
			"played on this PC only after \"%s\" is taken out of the mods folder.", of, of)
	}
	return m, nil
}

// deleted is POST /api/delete/{id}.
type deleted struct {
	Deleted string `json:"deleted"` // its name for the way back
	Where   string `json:"where"`   // the folder it is in now
}

func (s *Server) deletedDir() string { return filepath.Join(s.c.Data, "deleted") }

const deletedDraft = ".draft.json" // beside a deleted mod's folder: the draft it had

var deletedRE = regexp.MustCompile(`\A([a-z0-9_]{2,24})-\d{8}-\d{6}(-\d{1,3})?\z`)

func (s *Server) deleteMod(r *http.Request) (any, error) {
	id, err := checkedID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	s.files.Lock()
	defer s.files.Unlock()
	if _, err := s.readMod(id); err != nil {
		return nil, err
	}
	if err := s.own(id); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.deletedDir(), 0o755); err != nil {
		return nil, err
	}
	base := id + "-" + time.Now().Format("20060102-150405")
	name := base
	for n := 2; exists(filepath.Join(s.deletedDir(), name)); n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	to := filepath.Join(s.deletedDir(), name)
	if err := s.move(s.modDir(id), to, name); err != nil {
		return nil, err
	}
	if err := os.Rename(s.draftFile(id), to+deletedDraft); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.c.Logf("the mod editor: the draft of %s: %v", id, err)
	}
	s.c.Logf("the mod editor: %s was deleted: it is in %s", id, to)
	return deleted{name, to}, nil
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// move moves a mod's folder between the mods folder and the deleted ones, where it is called name. Between two disks,
// where a rename can't, it is copied whole before the first is removed: into <dot name>.tmp beside to; from gets the dot
// name; the copy gets its place; from goes. finishMoves tells from what is there how far a program that ended came.
func (s *Server) move(from, to, name string) error {
	if !otherDisk(from, to) {
		return rename(from, to)
	}
	list, err := listFolder(from)
	if err != nil {
		return err
	}
	if len(list) > modc.MaxPackageFiles {
		return errTooBig
	}
	list = append(list, source{rel: modc.FileName})
	dot := fmt.Sprintf("%s-%d-%s", stageDir, os.Getpid(), name)
	gone, tmp := filepath.Join(filepath.Dir(from), dot), filepath.Join(filepath.Dir(to), dot+".tmp")
	os.RemoveAll(tmp)
	if err = os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, f := range list {
		p := filepath.Join(tmp, filepath.FromSlash(f.rel))
		if f.dir {
			err = os.Mkdir(p, 0o755)
		} else {
			err = copyFile(filepath.Join(from, filepath.FromSlash(f.rel)), p)
		}
		if err != nil {
			os.RemoveAll(tmp)
			return err
		}
	}
	// the original leaves its place in one step first, so no half of it stays when a file of it is held open
	if err := rename(from, gone); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if err := rename(tmp, to); err != nil {
		if rename(gone, from) == nil { // else the next start puts it right: until then the copy is the only whole one
			os.RemoveAll(tmp)
		}
		return err
	}
	if err := removeAll(gone); err != nil { // the mod is in its new place; the next start tries again
		s.c.Logf("the mod editor: %s: %v", gone, err)
	}
	return nil
}

var moveRE = regexp.MustCompile(`\A\.mod-editor-(\d+)-([a-z0-9_]{2,24}-\d{8}-\d{6}(?:-\d{1,3})?)(\.tmp)?\z`)

// finishMoves takes back or finishes what a program that ended in the middle of a move left.
func (s *Server) finishMoves() {
	for _, back := range []bool{false, true} {
		first, second := s.c.Mods, s.deletedDir()
		if back {
			first, second = second, first
		}
		left := map[string]string{} // the dot name: the name in deleted\
		for i, dir := range []string{first, second} {
			ents, _ := os.ReadDir(dir)
			for _, e := range ents {
				m := moveRE.FindStringSubmatch(e.Name())
				if m == nil || (m[3] != "") != (i == 1) {
					continue
				}
				if pid, err := strconv.Atoi(m[1]); err == nil && (pid == os.Getpid() || !running(pid)) {
					left[strings.TrimSuffix(e.Name(), ".tmp")] = m[2]
				}
			}
		}
		for dot, name := range left {
			id := deletedRE.FindStringSubmatch(name)[1]
			from, to := s.modDir(id), filepath.Join(s.deletedDir(), name)
			if back {
				from, to = to, from
			}
			gone, tmp := filepath.Join(first, dot), filepath.Join(second, dot+".tmp")
			var err error
			switch {
			case !exists(gone) && exists(from): // it was still copying
				err = os.RemoveAll(tmp)
			case !exists(gone):
				err = errors.New("the mod itself is gone, so the copy stays")
			case !exists(tmp) && exists(to): // it was removing the first
				if err = os.RemoveAll(gone); back {
					s.draftBack(id, from)
				}
			case !exists(from):
				if err = os.Rename(gone, from); err == nil {
					err = os.RemoveAll(tmp)
				}
			case exists(tmp) && !exists(to):
				if err = os.Rename(tmp, to); err == nil {
					err = os.RemoveAll(gone)
				}
			default:
				err = errors.New("both places are taken, so it stays")
			}
			s.c.Logf("the mod editor: %s was left in the middle of a move: %s (%v)", id, dot, err)
		}
	}
}

func (s *Server) undelete(r *http.Request) (any, error) {
	q, err := body[struct{ Deleted string }](r)
	if err != nil {
		return nil, err
	}
	m := deletedRE.FindStringSubmatch(q.Deleted)
	if m == nil || !validID(m[1]) {
		return nil, refuse(400, "id", "There is no deleted mod of this name.")
	}
	id, from := m[1], filepath.Join(s.deletedDir(), q.Deleted)
	s.files.Lock()
	defer s.files.Unlock()
	if !isPlain(filepath.Join(from, modc.FileName)) {
		return nil, refuse(404, "gone", "This deleted mod isn't there any more.")
	}
	if exists(s.modDir(id)) {
		return nil, refuse(409, "exists", "There is a mod in its place now, so it wasn't brought back. It is still in %s.", from)
	}
	if err := os.MkdirAll(s.c.Mods, 0o755); err != nil {
		return nil, err
	}
	if err := s.move(from, s.modDir(id), q.Deleted); err != nil {
		return nil, err
	}
	s.draftBack(id, from)
	return made{ID: id}, nil
}

// draftBack gives a mod that was brought back from the folder from the draft it had, unless it has a newer one.
func (s *Server) draftBack(id, from string) {
	if d := from + deletedDraft; !exists(d) {
	} else if exists(s.draftFile(id)) {
		os.Remove(d)
	} else {
		os.Rename(d, s.draftFile(id))
	}
}
