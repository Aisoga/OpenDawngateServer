package modedit

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup/testgame"
)

// picture is a card.png that the format takes.
func picture() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, 64, 64)))
	return b.Bytes()
}

// zipFiles reads a zip: its names and texts.
func zipFiles(t *testing.T, file string) map[string]string {
	t.Helper()
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	return out
}

func TestZip(t *testing.T) {
	r := newRig(t, testgame.Dir(t), false)
	r.ready()
	var shown []string
	defer func(was func(string) error) { showFile = was }(showFile)
	showFile = func(f string) error { shown = append(shown, f); return nil }

	id := r.put(filepath.Join(testMods, "tm_maps"))
	dir := filepath.Join(r.c.Mods, id)
	os.WriteFile(filepath.Join(dir, "card.png"), picture(), 0o644)
	p, err := moddist.FolderPackage(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, n := range p.Names() {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(n)))
		if err != nil {
			t.Fatal(err)
		}
		want[id+"/"+n] = string(b)
	}
	if len(want) < 3 {
		t.Fatalf("the fixture brings no files: %v", p.Names())
	}
	left := []any{"maps/TM_ModMap/my pic.png", "maps/TM_ModMap/notes.txt"} // nothing that a server gives on
	for _, n := range left {
		os.WriteFile(filepath.Join(dir, filepath.FromSlash(n.(string))), []byte("x"), 0o644)
	}
	before := hashTree(t, r.c.Mods)
	r.refused("/api/zip-show/"+id, object{}, 404, "gone")
	file := filepath.Join(r.c.Data, "to-send", id+".zip")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("an older one"), 0o644)
	o := r.ok("/api/zip/"+id, object{"base": sum([]byte(r.read(id)))})
	if o["file"] != id+".zip" || !reflect.DeepEqual(o["left"], left) {
		t.Errorf("the answer: %v, want the left ones %v", o, left)
	}
	if got := zipFiles(t, file); !reflect.DeepEqual(got, want) {
		t.Errorf("the zip holds %d files, want %d: %v", len(got), len(want), got)
	}
	if hashTree(t, r.c.Mods) != before {
		t.Error("the mods folder changed")
	}
	ents, _ := os.ReadDir(filepath.Dir(file))
	if len(ents) != 1 {
		t.Errorf("beside the zip: %v", ents)
	}
	r.ok("/api/zip-show/"+id, object{})
	if abs, _ := filepath.Abs(file); !slices.Equal(shown, []string{abs}) {
		t.Errorf("shown: %q", shown)
	}
	showFile = func(string) error { return errors.New("no") }
	if msg := r.refused("/api/zip-show/"+id, object{}, 500, "failed"); !strings.Contains(msg, filepath.Dir(file)) {
		t.Errorf("without Explorer: %q", msg)
	}

	// a picture that the map needs can't be left out
	mj := filepath.Join(dir, "maps", "TM_ModMap", "map.json")
	b, _ := os.ReadFile(mj)
	b, n := regexp.MustCompile(`"display": "[^"]*"`).ReplaceAll(b, []byte(`"display": "my pic.png"`)), 0
	if n = strings.Count(string(b), "my pic.png"); n != 1 {
		t.Fatalf("the map names the picture %d times", n)
	}
	os.WriteFile(mj, b, 0o644)
	if msg := r.refused("/api/zip/"+id, object{}, 422, "name"); !strings.Contains(msg, "maps/TM_ModMap/my pic.png") {
		t.Errorf("a needed picture: %q", msg)
	}
	if got := zipFiles(t, file); !reflect.DeepEqual(got, want) {
		t.Error("a refused packing changed the zip that was there")
	}
}

func TestZipRefusals(t *testing.T) {
	r := newRig(t, "", false)
	r.ready()
	r.write("tm_a", `{"format": 1, "id": "tm_a", "title": "A"}`)
	r.refused("/api/zip/tm_none", object{}, 404, "gone")
	r.refused("/api/zip/con", object{}, 400, "id")
	r.refused("/api/zip-show/con", object{}, 400, "id")
	r.refused("/api/zip/tm_a", object{"base": strings.Repeat("0", 64)}, 409, "changed")
	r.write("tm_noread", `{"format": 1,`)
	if msg := r.refused("/api/zip/tm_noread", object{}, 422, "unreadable"); strings.Contains(msg, "unexpected") {
		t.Errorf("the parser's words: %q", msg)
	}
	r.write("tm_bad", `{"format": 1, "id": "tm_bad", "title": "B", "rules": {"startLevel": 900}}`)
	code, o := r.call("/api/zip/tm_bad", object{})
	if f, _ := o["finding"].(object); code != 422 || o["code"] != "errors" || f["path"] != "rules.startLevel" ||
		o["error"] != "One thing has to be fixed before you can upload this." {
		t.Errorf("a mistake: %d %v", code, o)
	}
	r.deliver("tm_a")
	r.refused("/api/zip/tm_a", object{}, 403, "server")
	if ents, _ := os.ReadDir(filepath.Join(r.c.Data, "to-send")); len(ents) != 0 {
		t.Errorf("a refused mod left %v", ents)
	}
}
