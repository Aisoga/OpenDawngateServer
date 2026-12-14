package site

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/store"
)

// fakeLoadouts is PublicData and LoadoutData: it records the saves and answers a refusal when err is set.
type fakeLoadouts struct {
	fakePublic
	mu    sync.Mutex
	users []int64
	saved []store.PerkPage
	err   error
}

func (l *fakeLoadouts) Loadouts(userID int64) (any, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.users = append(l.users, userID)
	if l.err != nil {
		return nil, l.err
	}
	return map[string]any{"ok": true, "format": 1, "pages": []any{}}, nil
}

func (l *fakeLoadouts) SaveLoadoutPage(userID int64, p store.PerkPage) (any, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.users = append(l.users, userID)
	if l.err != nil {
		return nil, l.err
	}
	l.saved = append(l.saved, p)
	return map[string]any{"id": p.ID, "name": p.Name}, nil
}

func loadoutFixture(t *testing.T) (*fixture, *fakeLoadouts) {
	t.Helper()
	l := &fakeLoadouts{}
	f := newFixture(t, accounts.Open, func(c *Config) { c.Public = l })
	f.signupJSON("loader", "", "dawngate1")
	return f, l
}

// The read: 401 without a session, by GET and POST with one, cross-site 403, the server's refusal and its error; no
// form-rate token (the TestAccountLimits rule for me).
func TestAccountLoadoutsRead(t *testing.T) {
	f, l := loadoutFixture(t)
	c := f.newClient()
	code, m, _ := f.jdo(c, "GET", accountPrefix+"loadouts", nil, nil)
	wantRefusal(t, "no session", code, m, 401, "Not logged in.", "")
	code, m, _ = f.jpost(c, "login", map[string]string{"name": "loader", "password": "dawngate1"}, nil)
	wantOK(t, "login", code, m)
	for _, how := range []string{"GET", "POST"} {
		var body any
		if how == "POST" {
			body = map[string]any{}
		}
		code, m, _ = f.jdo(c, how, accountPrefix+"loadouts", body, nil)
		wantOK(t, how, code, m)
		if m["format"] != float64(1) {
			t.Errorf("%s: %v", how, m)
		}
	}
	if len(l.users) != 2 || l.users[0] != l.users[1] || l.users[0] == 0 {
		t.Errorf("asked for %v", l.users)
	}
	code, m, _ = f.jdo(c, "GET", accountPrefix+"loadouts", nil, map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": ""})
	wantRefusal(t, "cross-site", code, m, 403, "another site", "")
	code, m, _ = f.jpost(c, "loadouts", map[string]any{"x": 1}, nil)
	wantRefusal(t, "unknown member", code, m, 400, "could not be read", "")
	l.err = &LoadoutRefusal{Status: 503, Text: "This server has no loadout editor (it runs without the game's content)."}
	code, m, _ = f.jdo(c, "GET", accountPrefix+"loadouts", nil, nil)
	wantRefusal(t, "refusal", code, m, 503, "no loadout editor", "")
	l.err = fmt.Errorf("disk on fire")
	code, m, _ = f.jdo(c, "GET", accountPrefix+"loadouts", nil, nil)
	wantRefusal(t, "error", code, m, 500, siteInternalFailed, "")
	if strings.Contains(fmt.Sprint(m), "fire") {
		t.Errorf("the error's reason in the answer: %v", m)
	}
	// without a LoadoutData: 503
	g := newFixture(t, accounts.Open, nil)
	g.signupJSON("plain", "", "dawngate1")
	gc := g.newClient()
	g.jpost(gc, "login", map[string]string{"name": "plain", "password": "dawngate1"}, nil)
	code, m, _ = g.jdo(gc, "GET", accountPrefix+"loadouts", nil, nil)
	wantRefusal(t, "no editor", code, m, 503, "no loadout editor", "")
	code, m, _ = g.jpost(gc, "savepage", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{}}, nil)
	wantRefusal(t, "no editor save", code, m, 503, "no loadout editor", "")
}

// The save: the members and their ranges, the page handed over as a store.PerkPage, the answer, the server's refusals
// with their field and problems.
func TestAccountSavePage(t *testing.T) {
	f, l := loadoutFixture(t)
	c := f.newClient()
	page := map[string]any{"id": 2, "version": 3, "name": "Mine", "shapes": []any{
		map[string]any{"id": 279208843, "cell": 0, "rotation": 0, "gems": []any{map[string]any{"id": 279208838, "socket": 3}}},
		map[string]any{"id": 279208845, "cell": 15, "rotation": 2},
	}}
	code, m, _ := f.jpost(c, "savepage", page, nil)
	wantRefusal(t, "no session", code, m, 401, "Not logged in.", "")
	f.jpost(c, "login", map[string]string{"name": "loader", "password": "dawngate1"}, nil)
	code, m, _ = f.jpost(c, "savepage", page, nil)
	wantOK(t, "save", code, m)
	if p, _ := m["page"].(map[string]any); p["name"] != "Mine" {
		t.Errorf("answer %v", m)
	}
	want := store.PerkPage{ID: 2, Version: 3, Name: "Mine", Shapes: []store.PerkShape{
		{ID: 279208843, Gems: []store.PerkGem{{ID: 279208838, Socket: 3}}}, {ID: 279208845, Cell: 15, Rotation: 2}}}
	if len(l.saved) != 1 || fmt.Sprint(l.saved[0]) != fmt.Sprint(want) {
		t.Errorf("saved %+v", l.saved)
	}
	// an empty page
	code, m, _ = f.jpost(c, "savepage", map[string]any{"id": 2, "version": 4, "name": "Empty", "shapes": []any{}}, nil)
	wantOK(t, "empty", code, m)
	if p := l.saved[1]; len(p.Shapes) != 0 {
		t.Errorf("empty page %+v", p)
	}
	// the members and ranges
	for _, c2 := range []struct {
		what  string
		body  map[string]any
		field string
		text  string
	}{
		{"no id", map[string]any{"version": 1, "name": "x", "shapes": []any{}}, "id", "which page"},
		{"no version", map[string]any{"id": 1, "name": "x", "shapes": []any{}}, "version", "version"},
		{"no name", map[string]any{"id": 1, "version": 1, "shapes": []any{}}, "name", "name"},
		{"no shapes", map[string]any{"id": 1, "version": 1, "name": "x"}, "shapes", "[] for an empty page"},
		{"null shapes", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": nil}, "shapes", "[] for an empty page"},
		{"id 0", map[string]any{"id": 0, "version": 1, "name": "x", "shapes": []any{}}, "id", "You have no page 0."},
		{"version 0", map[string]any{"id": 1, "version": 0, "name": "x", "shapes": []any{}}, "version", "1 or more"},
		{"cell 16", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{map[string]any{"id": 5, "cell": 16}}}, "shapes", "cell 16"},
		{"cell 300", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{map[string]any{"id": 5, "cell": 300}}}, "shapes", "cell 300"},
		{"rotation -1", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{map[string]any{"id": 5, "rotation": -1}}}, "shapes", "rotation -1"},
		{"stone 0", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{map[string]any{"id": 0}}}, "shapes", "0 is not a Spiritstone"},
		{"stone too big", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{map[string]any{"id": int64(1) << 33}}}, "shapes", "is not a Spiritstone"},
		{"socket 256", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{map[string]any{"id": 5,
			"gems": []any{map[string]any{"id": 6, "socket": 256}}}}}, "shapes", "no socket 256"},
		{"spark 0", map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{map[string]any{"id": 5,
			"gems": []any{map[string]any{"id": 0, "socket": 1}}}}}, "shapes", "is not a Spark"},
	} {
		code, m, _ := f.jpost(c, "savepage", c2.body, nil)
		wantRefusal(t, c2.what, code, m, 400, c2.text, c2.field)
		if p, isList := m["problems"].([]any); !isList || len(p) != 0 {
			t.Errorf("%s: problems %v", c2.what, m["problems"])
		}
	}
	code, m, _ = f.jpost(c, "savepage", `{"id": 1, "version": 1, "name": "x", "shapes": [], "extra": true}`, nil)
	wantRefusal(t, "unknown member", code, m, 400, "could not be read", "")
	code, m, _ = f.jpost(c, "savepage", `{"id": 1.5, "version": 1, "name": "x", "shapes": []}`, nil)
	wantRefusal(t, "a fraction", code, m, 400, "could not be read", "")
	if len(l.saved) != 2 {
		t.Errorf("%d saves after the refusals", len(l.saved))
	}
	// the server's refusals: status, field, problems
	l.err = &LoadoutRefusal{Status: 400, Text: "Spiritstone 2 (B) overlaps Spiritstone 1 (A).", Field: "shapes",
		Problems: []string{"Spiritstone 2 (B) overlaps Spiritstone 1 (A).", "A: 2 on this page, you own 1."}}
	code, m, _ = f.jpost(c, "savepage", page, nil)
	wantRefusal(t, "problems", code, m, 400, "overlaps", "shapes")
	if p, _ := m["problems"].([]any); len(p) != 2 {
		t.Errorf("problems %v", m["problems"])
	}
	l.err = &LoadoutRefusal{Status: 409, Text: "You are logged in to the game. Log out of the game to edit your Loadouts here."}
	code, m, _ = f.jpost(c, "savepage", page, nil)
	wantRefusal(t, "in game", code, m, 409, "Log out of the game", "")
	if !strings.Contains(f.logText(), "refused: You are logged in to the game") {
		t.Errorf("log:\n%s", f.logText())
	}
	// cross-site, form, GET: refused before the body
	code, m, _ = f.jpost(c, "savepage", page, map[string]string{"Sec-Fetch-Site": "cross-site"})
	wantRefusal(t, "cross-site", code, m, 403, "another site", "")
	code, m, h := f.jdo(c, "GET", accountPrefix+"savepage", nil, nil)
	wantRefusal(t, "GET", code, m, 405, "only POST", "")
	if h.Get("Allow") != "POST" {
		t.Errorf("Allow %q", h.Get("Allow"))
	}
}

// The largest page a save can carry fits the site's 8 KB body limit: 16 Spiritstones with 8 Sparks each (build 854's
// most is 7 sockets), every id 10 digits, a name of 24 four-byte characters, as JSON.stringify writes it.
func TestAccountSavePageSize(t *testing.T) {
	gems := make([]string, 8)
	for i := range gems {
		gems[i] = fmt.Sprintf(`{"id":4294967295,"socket":%d}`, i)
	}
	shapes := make([]string, 16)
	for i := range shapes {
		shapes[i] = fmt.Sprintf(`{"id":4294967295,"cell":%d,"rotation":3,"gems":[%s]}`, i, strings.Join(gems, ","))
	}
	body := fmt.Sprintf(`{"id":4294967295,"version":4294967295,"name":"%s","shapes":[%s]}`, strings.Repeat("😀", 24),
		strings.Join(shapes, ","))
	if len(body) >= maxBody {
		t.Errorf("the largest save is %d bytes, the limit %d", len(body), maxBody)
	}
	f, l := loadoutFixture(t)
	c := f.newClient()
	f.jpost(c, "login", map[string]string{"name": "loader", "password": "dawngate1"}, nil)
	code, m, _ := f.jpost(c, "savepage", body, nil)
	wantOK(t, "the largest save", code, m)
	if len(l.saved) != 1 || len(l.saved[0].Shapes) != 16 || len(l.saved[0].Shapes[15].Gems) != 8 {
		t.Errorf("saved %+v", l.saved)
	}
	t.Logf("the largest save: %d bytes", len(body))
}
