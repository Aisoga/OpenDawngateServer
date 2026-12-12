package launcher

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dawngate/server/internal/content"
)

// fullMatchIcons is how many icons the tests ask for at once (build 854 has 106 match items).
const fullMatchIcons = 100

func fullMatchIcon(i int) string { return fmt.Sprintf("Item_%03d.png", i) }

// fullMatchServer is a front in a session with a real dgserver that has the public server's limits (30 new connections
// from an address at once, then one a second) and fullMatchIcons items with an icon each.
func fullMatchServer(t *testing.T) (*Front, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "content.json")
	c := &content.Content{Format: content.Format}
	dir := content.IconDir(file)
	os.MkdirAll(dir, 0o755)
	icon := iconPNG(t, 64, 64, "")
	for i := 0; i < fullMatchIcons; i++ {
		c.MatchItems = append(c.MatchItems, content.MatchItem{Name: strings.TrimSuffix(fullMatchIcon(i), ".png"), Title: "x"})
		if err := os.WriteFile(filepath.Join(dir, fullMatchIcon(i)), icon, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Write(file); err != nil {
		t.Fatal(err)
	}
	return guardFront(t, func(*Front) *gameGuard { return nil }, "--content", file, "--limits", "on")
}

// stubOwnIcons makes read stand for reading the player copy's icons, and gives the front a copy.
func stubOwnIcons(t *testing.T, f *Front, read func(string) (map[string][]byte, error)) {
	t.Helper()
	old := readOwnIcons
	readOwnIcons = read
	t.Cleanup(func() { readOwnIcons = old })
	f.listMu.Lock()
	f.listCopy = t.TempDir()
	f.listMu.Unlock()
}

// askAllIcons asks for a full match's icons as the game's web view does, six connections at a time, and counts the
// answers by status.
func askAllIcons(t *testing.T) map[int]int {
	t.Helper()
	var mu sync.Mutex
	var wg sync.WaitGroup
	n := map[int]int{}
	sem := make(chan struct{}, 6)
	for i := 0; i < fullMatchIcons; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r, _ := frontGet(t, http.MethodGet, webRoot+"/common/itemicons/"+fullMatchIcon(i), nil)
			mu.Lock()
			n[r.StatusCode]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	return n
}

// refusals is how often the server's connection limit refused this player: the log's line (one a minute).
func refusals(t *testing.T, log string) int {
	t.Helper()
	return strings.Count(readLogs(t, log), "limits: tunnel connection")
}

// ICONLOAD: every icon of a full match at the first view, from a server with the public limits. Before, each icon was
// a new connection to the server: 27 came, its limit (1/s, burst 30) refused the other 73 and the page kept letters.
func TestItemIconsFullMatch(t *testing.T) {
	f, logA := fullMatchServer(t)
	own := iconPNG(t, 32, 32, "")
	var reads atomic.Int32
	stubOwnIcons(t, f, func(copy string) (map[string][]byte, error) {
		reads.Add(1)
		time.Sleep(50 * time.Millisecond) // the requests that come meanwhile wait
		m := map[string][]byte{}
		for i := 1; i < fullMatchIcons; i++ { // all but the first, a server's own item
			m[fullMatchIcon(i)] = own
		}
		return m, nil
	})
	frontGet(t, http.MethodGet, webRoot+"/common/history.html", nil)
	if n := askAllIcons(t); n[http.StatusOK] != fullMatchIcons {
		t.Errorf("the first view's answers by status: %v, want %d times 200", n, fullMatchIcons)
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("the copy's icons were read %d times", n)
	}
	if _, b := frontGet(t, http.MethodGet, webRoot+"/common/itemicons/"+fullMatchIcon(1), nil); !bytes.Equal(b, own) {
		t.Error("an icon the copy has isn't the copy's")
	}
	waitLog(t, logA, fullMatchIcon(0)+" -> 200 OK", 0) // the one the copy lacks came from the server
	if n := refusals(t, logA); n != 0 {
		t.Errorf("the server's connection limit refused the player %d times", n)
	}
	// a copy without the icon and a server without it: 404 at once, every time
	if r, _ := frontGet(t, http.MethodGet, webRoot+"/common/itemicons/Item_999.png", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("an icon nobody has: %d, want 404", r.StatusCode)
	}
}

// ICONLOAD: without the copy's icons (it can't be read) the server's are fetched at a pace its connection limit never
// sees: the first iconBurst at once, the rest 503 (the page asks again) and one more each 1/iconRate seconds; the
// player's other connections still get through. A failed read is tried again after ownIconRetry.
func TestItemIconsPaced(t *testing.T) {
	f, logA := fullMatchServer(t)
	var reads atomic.Int32
	stubOwnIcons(t, f, func(string) (map[string][]byte, error) {
		reads.Add(1)
		return nil, errors.New("no archives here")
	})
	n := askAllIcons(t)
	ok := n[http.StatusOK]
	if ok < iconBurst || ok > iconBurst+3 || n[http.StatusServiceUnavailable] != fullMatchIcons-ok {
		t.Errorf("the first view's answers by status: %v, want about %d times 200 and the rest 503", n, iconBurst)
	}
	time.Sleep(time.Duration(2.2 / iconRate * float64(time.Second)))
	if again := askAllIcons(t)[http.StatusOK]; again < ok+2 || again > ok+5 {
		t.Errorf("asked again %.1f s later: %d icons, want the %d that came before and about 2 more", 2.2/iconRate, again, ok)
	}
	for i := 0; i < 5; i++ {
		if r, _ := frontGet(t, http.MethodGet, webRoot+"/common/games.json?player=all&me=x", nil); r.StatusCode != http.StatusOK {
			t.Errorf("games.json after the icons: %d", r.StatusCode)
		}
	}
	if n := refusals(t, logA); n != 0 {
		t.Errorf("the server's connection limit refused the player %d times", n)
	}
	waitFrontLog(t, f, "item icons of the player copy: no archives here (the server's are used)")
	waitFrontLog(t, f, "later, more than 10 asked at once")
	if n := reads.Load(); n != 1 {
		t.Errorf("the copy's icons were read %d times within %v", n, ownIconRetry)
	}
	f.iconMu.Lock()
	f.icons.at = f.icons.at.Add(-2 * ownIconRetry)
	f.iconMu.Unlock()
	<-f.ownIconSet().done
	if n := reads.Load(); n != 2 {
		t.Errorf("%d reads after %v, want 2", n, 2*ownIconRetry)
	}
}

// The icons read before stay while the copy is being set up again (PauseList empties listCopy), another copy's are read anew.
func TestOwnIconsCopyChange(t *testing.T) {
	f := &Front{}
	if f.ownIconSet() != nil {
		t.Error("icons without a copy")
	}
	stubOwnIcons(t, f, func(copy string) (map[string][]byte, error) { panic("a hostile archive: " + copy) })
	o := f.ownIconSet()
	<-o.done
	if o.err == nil || o.png != nil {
		t.Errorf("a panic while reading: %v %v", o.err, o.png)
	}
	readOwnIcons = func(copy string) (map[string][]byte, error) { return map[string][]byte{"A.png": []byte(copy)}, nil }
	f.listCopy = "one"
	if b := f.ownIcon("A.png"); string(b) != "one" {
		t.Errorf("%q", b)
	}
	f.listCopy = ""
	if b := f.ownIcon("A.png"); string(b) != "one" {
		t.Errorf("while the copy is set up: %q", b)
	}
	f.listCopy = "two"
	if b := f.ownIcon("A.png"); string(b) != "two" || f.ownIcon("B.png") != nil {
		t.Errorf("another copy: %q", b)
	}
}
