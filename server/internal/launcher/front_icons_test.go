package launcher

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/web"
)

// iconPNG is a w x h PNG; with extra, a tEXt chunk holding it comes before IEND (bytes a re-encoding drops).
func iconPNG(t *testing.T, w, h int, extra string) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: uint8(x * 4), G: uint8(y * 4), B: 90, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if extra == "" {
		return b.Bytes()
	}
	raw := b.Bytes()
	iend := raw[len(raw)-12:]
	data := append([]byte("tEXt"), []byte("Comment\x00"+extra)...)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)-4))
	chunk = append(chunk, data...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(data))
	return append(append(append([]byte(nil), raw[:len(raw)-12]...), chunk...), iend...)
}

// iconServerContent writes a content file with match items and their icons beside it: Basic_Time a good 64-px icon
// with a text chunk, Huge_Item a 300-px picture, Not_Png a GIF's bytes; Basic_Spark has no file.
func iconServerContent(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "content.json")
	c := &content.Content{Format: content.Format, MatchItems: []content.MatchItem{{Name: "Basic_Time", Title: "Time", Cost: 380},
		{Name: "Basic_Spark", Title: "Spark"}, {Name: "Huge_Item", Title: "Huge"}, {Name: "Not_Png", Title: "Not a PNG"}}}
	if err := c.Write(file); err != nil {
		t.Fatal(err)
	}
	dir := content.IconDir(file)
	os.MkdirAll(dir, 0o755)
	for name, b := range map[string][]byte{"Basic_Time.png": iconPNG(t, 64, 64, "SERVER-BYTES"),
		"Huge_Item.png": iconPNG(t, 300, 300, ""), "Not_Png.png": []byte("GIF89a not a png at all")} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return file
}

// frontGet asks the front's HTTP port as the game does (one request per connection) and returns the answer.
func frontGet(t *testing.T, method, path string, hdr map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, "http://"+frontLocal+":"+strconv.Itoa(DefaultFrontPorts.HTTP)+path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	c := http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	r, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r, b
}

const webRoot = "/battlegrounds_live/live/www/client/1"

// MITEMS4: on the released path (Start-Client's front, the tunnel's gateway) the history page's item icons are the
// server's pictures, re-encoded by the front: before, the front answered them itself with 404 and the page drew letters.
func TestItemIconsThroughFront(t *testing.T) {
	lockAddresses(t)
	f, logA := guardFront(t, func(*Front) *gameGuard { return nil }, "--content", iconServerContent(t))
	icon := webRoot + "/common/itemicons/Basic_Time.png"
	r, b := frontGet(t, http.MethodGet, icon, nil)
	if r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("%s: %d %q, want the server's icon", icon, r.StatusCode, r.Header.Get("Content-Type"))
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
		t.Fatalf("the icon: %v %v", err, img)
	}
	if bytes.Contains(b, []byte("SERVER-BYTES")) {
		t.Error("the server's bytes reached the game as they were: the front must encode the picture anew")
	}
	if px := color.NRGBAModel.Convert(img.At(10, 5)).(color.NRGBA); px != (color.NRGBA{R: 40, G: 20, B: 90, A: 255}) {
		t.Errorf("a pixel changed: %v", px)
	}
	waitLog(t, logA, "Basic_Time.png -> 200 OK", 0) // the request reached the server's web.ItemIcons
	etag := r.Header.Get("ETag")
	if r2, b2 := frontGet(t, http.MethodGet, icon, map[string]string{"If-None-Match": etag}); etag == "" || r2.StatusCode != http.StatusNotModified || len(b2) != 0 {
		t.Errorf("If-None-Match %q: %d, %d bytes", etag, r2.StatusCode, len(b2))
	}
	if r3, b3 := frontGet(t, http.MethodHead, icon, nil); r3.StatusCode != http.StatusOK || len(b3) != 0 {
		t.Errorf("HEAD: %d, %d bytes", r3.StatusCode, len(b3))
	}
	for _, p := range []string{"Basic_Spark.png", "Huge_Item.png", "Not_Png.png", "..%2Fcontent.json", "a/Basic_Time.png",
		"Basic_Time.PNG", "Basic%5FTime.png", ""} {
		if r, _ := frontGet(t, http.MethodGet, webRoot+"/common/itemicons/"+p, nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("%q: %d, want 404", p, r.StatusCode)
		}
	}
	waitFrontLog(t, f, "Huge_Item.png: refused: 300 x 300 pixels")
	waitFrontLog(t, f, "Not_Png.png: refused: not a PNG")
	// asked again: from the session's cache, the server isn't asked twice for a known answer
	frontGet(t, http.MethodGet, webRoot+"/common/itemicons/Huge_Item.png", nil)
	if n := strings.Count(frontLogText(t, f), "Huge_Item.png: refused"); n != 1 {
		t.Errorf("the refused icon was fetched %d times", n)
	}
}

// Every file the home and history pages ask for answers on the released path: the pages themselves from
// Start-Client's own copy, their JSON from the server, the item icons from the server through the front. A file a page
// starts asking for later fails here until this test knows where it comes from.
func TestHistoryPagesFilesThroughFront(t *testing.T) {
	lockAddresses(t)
	_, logA := guardFront(t, func(*Front) *gameGuard { return nil }, "--content", iconServerContent(t))
	asked := map[string]bool{}
	files := regexp.MustCompile(`"([a-z_]+\.(?:json|html))[?"]`)
	for _, page := range [][]byte{web.HomePage(), web.HistoryPage()} {
		for _, m := range files.FindAllSubmatch(page, -1) {
			asked[string(m[1])] = true
		}
		if bytes.Contains(page, []byte(`"itemicons/"`)) {
			asked["itemicons"] = true
		}
	}
	known := map[string]func(){
		"home.html":    func() { pageFrom(t, "home.html", web.HomePage()) },
		"history.html": func() { pageFrom(t, "history.html?embed=1&latest=1", web.HistoryPage()) },
		"home.json":    func() { jsonFrom(t, logA, "home.json?n=1", http.StatusOK) },
		"games.json":   func() { jsonFrom(t, logA, "games.json?player=all&me=x&r=1", http.StatusOK) },
		"game.json":    func() { jsonFrom(t, logA, "game.json?id=7&me=x&r=2", http.StatusNotFound) },
		"itemicons": func() {
			if r, _ := frontGet(t, http.MethodGet, webRoot+"/common/itemicons/Basic_Time.png", nil); r.StatusCode != http.StatusOK {
				t.Errorf("itemicons: %d", r.StatusCode)
			}
		},
	}
	if len(asked) < 6 {
		t.Errorf("the pages ask for %v: fewer files than expected (the pattern no longer finds them?)", asked)
	}
	for file := range asked {
		check, ok := known[file]
		if !ok {
			t.Errorf("a page asks for %s: add where it comes from on the released path (front.go serveHTTP) and check it here", file)
			continue
		}
		check()
	}
}

func pageFrom(t *testing.T, path string, want []byte) {
	t.Helper()
	if r, b := frontGet(t, http.MethodGet, webRoot+"/common/"+path, nil); r.StatusCode != http.StatusOK || !bytes.Equal(b, want) {
		t.Errorf("%s: %d, %d bytes: not Start-Client's own page", path, r.StatusCode, len(b))
	}
}

// jsonFrom checks that a page's JSON came from the server: its status and its log line.
func jsonFrom(t *testing.T, logA, path string, status int) {
	t.Helper()
	r, b := frontGet(t, http.MethodGet, webRoot+"/common/"+path, nil)
	if r.StatusCode != status || !json200(b) {
		t.Errorf("%s: %d %q", path, r.StatusCode, b)
	}
	waitLog(t, logA, path[:strings.Index(path, "?")], 0)
}

func json200(b []byte) bool { return len(b) > 0 && b[0] == '{' }

func frontLogText(t *testing.T, f *Front) string {
	t.Helper()
	b, _ := os.ReadFile(f.Log.Path) // guardFront's front.log
	return string(b)
}

func waitFrontLog(t *testing.T, f *Front, want string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(frontLogText(t, f), want) {
			return
		}
	}
	t.Errorf("the front's log has no %q:\n%s", want, frontLogText(t, f))
}
