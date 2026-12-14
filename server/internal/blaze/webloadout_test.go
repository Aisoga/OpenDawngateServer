package blaze

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/store"
)

// webContent is the starter page's content with build 854's outlines and socket positions of the three shapes, and a
// withheld Spiritstone, which the catalog never shows.
func webContent(t *testing.T) *content.Content {
	t.Helper()
	c := starterContent(t)
	for i := range c.Perks {
		p := &c.Perks[i]
		switch p.CatalogID {
		case idVigor: // rectangle16
			p.Outline = [][][2]float32{{{0, 0}, {2, 0}, {2, 4}, {0, 4}}}
			p.SocketAt = [][2]float32{{0.5, 0.5}, {1.5, 1.5}, {0.5, 2.5}, {1.5, 3.5}}
		case idBravery: // square8
			p.Outline = [][][2]float32{{{0, 0}, {2, 0}, {2, 2}, {0, 2}}}
			p.SocketAt = [][2]float32{{0.5, 0.5}, {1.5, 1.5}}
		case idFervor: // triangle4_starter
			p.Outline = [][][2]float32{{{2, 0}, {2, 2}, {0, 2}}}
			p.SocketAt = [][2]float32{{1.4, 1.4}}
		}
		if p.Kind == content.KindShape {
			p.ShortName, p.Description = p.Name+" short", p.Name+" text"
		}
	}
	c.Items = append(c.Items, content.Item{CatalogID: idVanguard, Name: "vanguard", Type: "perk", ItemType: content.ItemPerkShape,
		Status: content.StatusNone, MaxOwnable: 1})
	c.Perks = append(c.Perks, content.Perk{Name: "Vanguard", Kind: content.KindShape, CatalogID: idVanguard, MaxOwnable: 1,
		Sockets: []string{"any"}, Outline: [][][2]float32{{{0, 0}, {1, 0}, {1, 1}, {0, 1}}}, SocketAt: [][2]float32{{0.5, 0.5}}})
	return writeLoad(t, c)
}

// webServer is a server with webContent, an in-memory store and the default policy (every page from the start).
func webServer(t *testing.T) (*Server, *strings.Builder) {
	t.Helper()
	var log strings.Builder
	s := &Server{Content: webContent(t), Store: store.New(), Log: logging.New(&log), Policy: DefaultPolicy(),
		Now: func() time.Time { return time.Unix(testTime, 0) }}
	s.Policy.Owned = content.OwnStarter
	return s, &log
}

// siteAccount makes an account as the website's sign-up does: no grant, no pages.
func siteAccount(t *testing.T, s *Server, mail string) int64 {
	t.Helper()
	a, _, err := s.Store.Login(mail, time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if a.Granted || len(a.PerkPages) != 0 {
		t.Fatalf("a new account with %+v", a)
	}
	return a.UserID
}

// The read for an account that never logged in to the game: it gets its start items and every page (the first the
// starter page) as at a game login; the catalog has the three stones and three Sparks with the owned counts, the
// outlines, the sockets and the texts, never the withheld stone; the starter page's stats; and with --start-pages 1
// and 2 the account has one or two pages.
func TestWebLoadoutsRead(t *testing.T) {
	for _, c := range []struct {
		start uint32
		pages int
	}{{0, DefaultPerkPages}, {1, 1}, {2, 2}} {
		s, log := webServer(t)
		s.Policy.StartPages = c.start
		user := siteAccount(t, s, "web@example.com")
		got, ref := s.WebLoadouts(user)
		if ref != nil {
			t.Fatalf("start %d: %v", c.start, ref)
		}
		if !got.OK || got.Format != WebLoadoutsFormat || got.InGame || !got.Editable || got.ReadOnly != "" ||
			got.PageLimit != DefaultPerkPages || len(got.Pages) != c.pages {
			t.Fatalf("start %d: %+v", c.start, got)
		}
		if got.Board != (WebBoard{Columns: 4, Rows: 4, MaxShapes: 16, NameMax: 24}) {
			t.Errorf("board %+v", got.Board)
		}
		first := got.Pages[0]
		if first.ID != 1 || first.Name != "Starter" || first.Version != 1 || len(first.Shapes) != 4 || len(first.Problems) != 0 {
			t.Errorf("start %d: page 1 %+v", c.start, first)
		}
		stats := map[string]float64{}
		for _, a := range first.Stats.Attributes {
			stats[a.ID+"/"+a.Op] = a.Value
		}
		if len(stats) != 4 || stats["MaxHealth/Add"] != 108 || stats["Power/Add"] != 9 || stats["Haste/Add"] != 4 ||
			stats["PhysicalDamageReduction/Add"] != 4 {
			t.Errorf("stats %v", stats)
		}
		for _, p := range got.Pages[1:] {
			if len(p.Shapes) != 0 || p.Shapes == nil || len(p.Problems) != 0 || p.Problems == nil {
				t.Errorf("page %+v", p)
			}
		}
		owned := map[uint32]uint32{}
		for _, st := range got.Stones {
			owned[st.ID] = st.Owned
			if st.ID == idVanguard {
				t.Error("the withheld stone is in the catalog")
			}
			if st.ID == idFervor && (st.Area != 2 || len(st.Sockets) != 1 || st.Sockets[0] != (WebSocket{Colour: "red", X: 1.4, Y: 1.4}) ||
				st.Title != "" || st.ShortName != "Starter_HastePower_R1 short" || st.Description != "Starter_HastePower_R1 text" ||
				st.Category != "defense" || st.MaxOwnable != 2 || len(st.Outline) != 1 || len(st.Attributes) != 2) {
				t.Errorf("Fervor %+v", st)
			}
		}
		for _, sp := range got.Sparks {
			owned[sp.ID] = sp.Owned
		}
		want := map[uint32]uint32{idFervor: 2, idBravery: 1, idVigor: 1, idHealth: 2, idPower: 2, idHaste: 4}
		if len(got.Stones) != 3 || len(got.Sparks) != 3 || len(owned) != len(want) {
			t.Errorf("%d stones, %d sparks: %v", len(got.Stones), len(got.Sparks), owned)
		}
		for id, n := range want {
			if owned[id] != n {
				t.Errorf("owned %d: %d, want %d", id, owned[id], n)
			}
		}
		// a second read changes nothing and logs nothing
		before := log.Len()
		again, _ := s.WebLoadouts(user)
		if a, _ := json.Marshal(again); string(a) != mustJSON(t, got) || log.Len() != before {
			t.Errorf("the second read differs")
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A save round trip and every refusal of the save.
func TestWebSavePage(t *testing.T) {
	s, log := webServer(t)
	user := siteAccount(t, s, "web@example.com")
	if _, ref := s.WebLoadouts(user); ref != nil {
		t.Fatal(ref)
	}
	vigor := store.PerkShape{ID: idVigor, Cell: 0, Gems: []store.PerkGem{{ID: idHaste, Socket: 0}, {ID: idHaste, Socket: 3}}}
	bravery := store.PerkShape{ID: idBravery, Cell: 2, Rotation: 0, Gems: []store.PerkGem{{ID: idPower, Socket: 1}}}
	page := store.PerkPage{ID: 2, Name: "  My page ", Version: 1, Shapes: []store.PerkShape{vigor, bravery}}
	got, ref := s.SaveWebPage(user, page)
	if ref != nil {
		t.Fatal(ref)
	}
	if got.ID != 2 || got.Name != "My page" || got.Version != 2 || len(got.Shapes) != 2 || len(got.Problems) != 0 {
		t.Errorf("saved %+v", got)
	}
	a, _ := s.Store.Account(user)
	if p := a.Page(2); p.Name != "My page" || p.Version != 2 || p.Status != 1 || len(p.Shapes) != 2 || len(p.Shapes[0].Gems) != 2 {
		t.Errorf("stored %+v", p)
	}
	if !strings.Contains(log.String(), `perk page 2 "My page" stored from the website (version 2, 2 shapes)`) {
		t.Errorf("log:\n%s", log)
	}
	// the read shows it (and Bravery is incomplete: no shape stats, the one Spark's)
	read, _ := s.WebLoadouts(user)
	if p := read.Pages[1]; p.Name != "My page" || p.Version != 2 || len(p.Shapes) != 2 {
		t.Errorf("read %+v", p)
	}
	// the starter page saved as it is, then cleared and renamed
	starter, _ := StarterPage(s.Content)
	starter.Version = 1
	if got, ref := s.SaveWebPage(user, starter); ref != nil || got.Version != 2 {
		t.Errorf("starter page: %v %+v", ref, got)
	}
	if got, ref := s.SaveWebPage(user, store.PerkPage{ID: 1, Name: "Empty", Version: 2}); ref != nil || got.Version != 3 ||
		len(got.Shapes) != 0 {
		t.Errorf("cleared: %v %+v", ref, got)
	}

	refused := func(what string, p store.PerkPage, status int, field, text string) {
		t.Helper()
		before, _ := s.Store.Account(user)
		_, ref := s.SaveWebPage(user, p)
		if ref == nil || ref.Status != status || ref.Field != field || !strings.Contains(ref.Text, text) {
			t.Errorf("%s: %+v, want %d %q %q", what, ref, status, field, text)
		}
		if after, _ := s.Store.Account(user); mustJSON(t, after.PerkPages) != mustJSON(t, before.PerkPages) {
			t.Errorf("%s: the pages changed", what)
		}
	}
	at := func(shapes ...store.PerkShape) store.PerkPage {
		return store.PerkPage{ID: 3, Name: "x", Version: 1, Shapes: shapes}
	}
	refused("no page", store.PerkPage{ID: 11, Name: "x", Version: 1}, 404, "id", "You have no page 11.")
	refused("page 0", store.PerkPage{ID: 0, Name: "x", Version: 1}, 404, "id", "You have no page 0.")
	refused("old version", store.PerkPage{ID: 2, Name: "x", Version: 1}, 409, "version", "it is at version 2 now")
	refused("empty name", store.PerkPage{ID: 3, Name: "   ", Version: 1}, 400, "name", "1 to 24 characters")
	refused("long name", store.PerkPage{ID: 3, Name: strings.Repeat("é", 25), Version: 1}, 400, "name", "1 to 24 characters")
	refused("control", store.PerkPage{ID: 3, Name: "a\tb", Version: 1}, 400, "name", "control characters")
	refused("overlap", at(vigor, store.PerkShape{ID: idBravery, Cell: 1}), 400, "shapes",
		"Spiritstone 2 (Starter_ArmorHealth_G2) overlaps Spiritstone 1 (Starter_HealthPower_B2).")
	refused("off the board", at(store.PerkShape{ID: idVigor, Cell: 3}), 400, "shapes", "doesn't fit on the board at cell 3")
	refused("off the board turned", at(store.PerkShape{ID: idVigor, Cell: 0, Rotation: 1}), 400, "shapes", "doesn't fit")
	refused("crossed triangles", at(store.PerkShape{ID: idFervor, Cell: 10}, store.PerkShape{ID: idFervor, Cell: 10, Rotation: 1}),
		400, "shapes", "Spiritstone 2 (Starter_HastePower_R1) overlaps Spiritstone 1")
	refused("cell 16", at(store.PerkShape{ID: idVigor, Cell: 16}), 400, "shapes", "aren't on the board")
	refused("rotation 4", at(store.PerkShape{ID: idVigor, Rotation: 4}), 400, "shapes", "aren't on the board")
	refused("not owned", at(store.PerkShape{ID: idVigor}, store.PerkShape{ID: idVigor, Cell: 2}), 400, "shapes",
		"Starter_HealthPower_B2: 2 on this page, you own 1.")
	refused("sparks not owned", at(store.PerkShape{ID: idVigor, Gems: []store.PerkGem{{ID: idHealth, Socket: 0}}}), 400, "shapes",
		"socket 0 takes a blue Spark")
	refused("no socket", at(store.PerkShape{ID: idVigor, Gems: []store.PerkGem{{ID: idHaste, Socket: 4}}}), 400, "shapes",
		"has no socket 4")
	refused("socket twice", at(store.PerkShape{ID: idVigor, Gems: []store.PerkGem{{ID: idHaste}, {ID: idHaste}}}), 400, "shapes",
		"socket 0 holds two Sparks")
	refused("unknown stone", at(store.PerkShape{ID: 42}), 400, "shapes", "42 is not a Spiritstone on this server")
	refused("withheld stone", at(store.PerkShape{ID: idVanguard}), 400, "shapes", "is not a Spiritstone on this server")
	refused("a Spark as a stone", at(store.PerkShape{ID: idHaste}), 400, "shapes", "is not a Spiritstone")
	refused("a stone as a Spark", at(store.PerkShape{ID: idVigor, Gems: []store.PerkGem{{ID: idFervor}}}), 400, "shapes",
		"is not a Spark on this server")
	many := make([]store.PerkShape, 17)
	for i := range many {
		many[i] = store.PerkShape{ID: idFervor, Cell: uint8(i % 16)}
	}
	refused("17 stones", at(many...), 400, "shapes", "at most 16 Spiritstones")
	// a refusal lists every problem
	if _, ref := s.SaveWebPage(user, at(store.PerkShape{ID: idVigor, Cell: 3}, store.PerkShape{ID: idVigor, Cell: 3})); ref == nil ||
		len(ref.Problems) != 4 { // both off the board, the overlap, one Vigor too many
		t.Errorf("problems %+v", ref)
	}
	// in the game: refused, and the read is read-only
	s.live.byUser = map[int64][]*liveSession{user: {{user: user}}}
	refused("in game", store.PerkPage{ID: 3, Name: "x", Version: 1}, 409, "", "Log out of the game")
	if r, _ := s.WebLoadouts(user); !r.InGame || r.Editable || r.ReadOnly != ReadOnlyInGame || len(r.Pages) != DefaultPerkPages {
		t.Errorf("in game: %+v", r)
	}
	s.live.byUser = nil
	if _, ref := s.SaveWebPage(user, store.PerkPage{ID: 3, Name: "x", Version: 1}); ref != nil {
		t.Errorf("after the game: %v", ref)
	}
}

// A stored page the checks would refuse (overlapping, more than owned) is still read, with its problems.
func TestWebLoadoutsStoredProblems(t *testing.T) {
	s, _ := webServer(t)
	user := siteAccount(t, s, "web@example.com")
	s.WebLoadouts(user)
	s.Store.Update(user, func(a *store.Account) {
		a.Page(2).Shapes = []store.PerkShape{{ID: idVigor}, {ID: idVigor, Cell: 1}}
	})
	r, _ := s.WebLoadouts(user)
	p := r.Pages[1]
	if len(p.Shapes) != 2 || len(p.Problems) != 2 || !strings.Contains(p.Problems[0], "overlaps") ||
		!strings.Contains(p.Problems[1], "2 on this page, you own 1") {
		t.Errorf("page %+v", p)
	}
}

// Without outlines (a content file from before) the read works read-only and the save is 503; without content both
// are 503.
func TestWebLoadoutsWithoutOutlines(t *testing.T) {
	s, _ := webServer(t)
	user := siteAccount(t, s, "web@example.com")
	s.Content = starterContent(t)
	r, ref := s.WebLoadouts(user)
	if ref != nil || r.Editable || r.ReadOnly != ReadOnlyNoOutlines || len(r.Pages) != DefaultPerkPages {
		t.Errorf("read %+v %v", r, ref)
	}
	for _, st := range r.Stones {
		if st.Outline == nil || len(st.Outline) != 0 || st.Area != 0 || st.Sockets[0].X != 0 {
			t.Errorf("stone %+v", st)
		}
	}
	if _, ref := s.SaveWebPage(user, store.PerkPage{ID: 2, Name: "x", Version: 1}); ref == nil || ref.Status != 503 {
		t.Errorf("save %v", ref)
	}
	s.Content = nil
	if _, ref := s.WebLoadouts(user); ref == nil || ref.Status != 503 || ref.Text != webNoEditor {
		t.Errorf("no content: %v", ref)
	}
	if _, ref := s.SaveWebPage(user, store.PerkPage{ID: 2, Name: "x", Version: 1}); ref == nil || ref.Status != 503 {
		t.Errorf("no content save: %v", ref)
	}
}

// The game's own save (updatePerkPage) keeps storing a page with an overlap and logs it; while the client is logged in
// the website's save is refused and its read is read-only; after the client's connection closed the account is out of
// the game at once.
func TestWebLoadoutsAndTheGame(t *testing.T) {
	path := filepath.Join(t.TempDir(), store.FileName)
	c := webContent(t)
	ps := newPipeSessionWith(t, func(s *Server) {
		st, err := openTestStore(t, path)
		if err != nil {
			t.Fatal(err)
		}
		s.Store, s.Content, s.Policy = st, c, DefaultPolicy()
		s.Policy.Owned = content.OwnStarter
	})
	ps.send(1, 0x28, 0, ps.request("login_request"))
	ps.next("login reply")
	user := store.FirstUserID
	if !ps.srv.InGame(user) {
		t.Fatal("not in the game after the login")
	}
	overlap := store.PerkPage{ID: 2, Name: "Overlap", Version: 2, Status: 1,
		Shapes: []store.PerkShape{{ID: idVigor}, {ID: idBravery, Cell: 1}}}
	ps.send(0x81F, CmdBGAUpdatePerkPage, 1, updatePageRequest(overlap))
	ps.expect(0x81F, CmdBGAUpdatePerkPage, fire.Reply, 1, "b7c_updateperkpage_reply")
	if _, ref := ps.srv.SaveWebPage(user, store.PerkPage{ID: 3, Name: "x", Version: 1}); ref == nil || ref.Status != 409 {
		t.Errorf("save in the game: %v", ref)
	}
	if r, _ := ps.srv.WebLoadouts(user); !r.InGame || r.Editable || len(r.Pages[1].Problems) != 1 {
		t.Errorf("read in the game: %+v", r.Pages[1])
	}
	log := ps.close()
	if !strings.Contains(log, "(updatePerkPage: page 2: Spiritstone 2 (Starter_ArmorHealth_G2) overlaps Spiritstone 1 "+
		"(Starter_HealthPower_B2).; stored anyway)") {
		t.Errorf("log:\n%s", log)
	}
	if ps.srv.InGame(user) {
		t.Error("still in the game after the connection closed")
	}
	if _, ref := ps.srv.SaveWebPage(user, store.PerkPage{ID: 3, Name: "x", Version: 1}); ref != nil {
		t.Errorf("save after the game: %v", ref)
	}
}

// artContent is webContent with the perk screen's pictures named (LOADWEB4), the withheld stone's too.
func artContent(t *testing.T) *content.Content {
	t.Helper()
	c := webContent(t)
	shapes := map[uint32]string{idVigor: "rectangle16", idBravery: "square8", idFervor: "triangle4_starter", idVanguard: "vanguard"}
	for i := range c.Perks {
		p := &c.Perks[i]
		p.Icon = "UI/" + p.Name + ".dds"
		if p.Kind == content.KindShape {
			p.Shape, p.BoardTexture = shapes[p.CatalogID], "UI/board_"+shapes[p.CatalogID]+".dds"
		} else {
			p.Symbol = "UI/grid_" + p.Name + ".dds"
		}
	}
	c.SocketTextures = map[string]string{"red": "UI/r.dds", "green": "UI/g.dds", "blue": "UI/b.dds", "any": "UI/a.dds"}
	return writeLoad(t, c)
}

// The read's picture fields: none at all without Server.LoadoutArt or when it serves nothing (the editor draws
// outlines); with it each listed stone's icon and board (one board per Shape), each Spark's icon and symbol, the
// sockets and the scale, a picture it doesn't serve left out; the withheld stone's pictures are never asked for.
func TestWebLoadoutsArt(t *testing.T) {
	s, _ := webServer(t)
	s.Content = artContent(t)
	user := siteAccount(t, s, "art@example.com")
	plain, _ := s.WebLoadouts(user)
	if j := mustJSON(t, plain); plain.Art != nil || strings.Contains(j, `"icon":`) || strings.Contains(j, `"board":"`) ||
		strings.Contains(j, `"symbol":`) || strings.Contains(j, `"art":`) {
		t.Errorf("pictures without LoadoutArt: %s", j)
	}
	files := map[string]bool{}
	for _, f := range s.Content.LoadoutArt() {
		files[f.File] = true
	}
	want := []string{"stone_Starter_ArmorHealth_G2.png", "board_square8.png", "stone_Starter_HastePower_R1.png",
		"board_triangle4_starter.png", "stone_Starter_HealthPower_B2.png", "board_rectangle16.png", "spark_FlatHaste.png",
		"sparksymbol_FlatHaste.png", "spark_FlatHealth.png", "sparksymbol_FlatHealth.png", "spark_FlatPower.png",
		"sparksymbol_FlatPower.png", "socket_red.png", "socket_green.png", "socket_blue.png", "socket_any.png"}
	for _, f := range want {
		if !files[f] {
			t.Errorf("LoadoutArt lacks %s", f)
		}
	}
	if len(files) != len(want) || files["stone_Vanguard.png"] || files["board_vanguard.png"] {
		t.Errorf("LoadoutArt %v", files)
	}
	var asked []string
	s.LoadoutArt = func(file string) string {
		asked = append(asked, file)
		return ""
	}
	if none, _ := s.WebLoadouts(user); none.Art != nil || mustJSON(t, none) != mustJSON(t, plain) {
		t.Errorf("a LoadoutArt that serves nothing: %s", mustJSON(t, none))
	}
	for _, f := range asked {
		if strings.Contains(f, "Vanguard") || strings.Contains(f, "vanguard") {
			t.Errorf("asked for %s", f)
		}
	}
	s.LoadoutArt = func(file string) string {
		if file == "spark_FlatPower.png" || file == "socket_green.png" { // not served
			return ""
		}
		return "/pics/" + file
	}
	got, _ := s.WebLoadouts(user)
	if got.Art == nil || got.Art.CellPixels != 64 || len(got.Art.Sockets) != 3 || got.Art.Sockets["any"] != "/pics/socket_any.png" ||
		got.Art.Sockets["green"] != "" {
		t.Errorf("art %+v", got.Art)
	}
	for _, st := range got.Stones {
		if st.ID == idVigor && (st.Icon != "/pics/stone_Starter_HealthPower_B2.png" || st.Board != "/pics/board_rectangle16.png") {
			t.Errorf("Vigor %q %q", st.Icon, st.Board)
		}
		if st.Icon == "" || st.Board == "" {
			t.Errorf("stone %s without pictures", st.Name)
		}
	}
	for _, sp := range got.Sparks {
		switch sp.Name {
		case "FlatPower":
			if sp.Icon != "" || sp.Symbol != "/pics/sparksymbol_FlatPower.png" {
				t.Errorf("FlatPower %q %q", sp.Icon, sp.Symbol)
			}
		default:
			if sp.Icon != "/pics/spark_"+sp.Name+".png" || sp.Symbol != "/pics/sparksymbol_"+sp.Name+".png" {
				t.Errorf("%s %q %q", sp.Name, sp.Icon, sp.Symbol)
			}
		}
	}
	// only fields added: every member of the plain read is in this one with the same value but the pictures
	var a, b map[string]any
	json.Unmarshal([]byte(mustJSON(t, plain)), &a)
	json.Unmarshal([]byte(mustJSON(t, got)), &b)
	delete(b, "art")
	for _, list := range []string{"spiritstones", "sparks"} {
		for _, x := range b[list].([]any) {
			m := x.(map[string]any)
			delete(m, "icon")
			delete(m, "board")
			delete(m, "symbol")
		}
	}
	if x, y := mustJSON(t, a), mustJSON(t, b); x != y {
		t.Errorf("the read changed beyond the picture fields")
	}
}

// passiveContent is webContent with passive lines (LOADWEB7): Fervor's (two modifiers, one without a line), a Spark's
// and the withheld stone's, whose text must never reach the read.
func passiveContent(t *testing.T) *content.Content {
	t.Helper()
	c := webContent(t)
	hoplite := content.PerkPassive{Modifier: "modifier_MediumPerk_ArmorToPower", Label: "Unique Passive", Name: "Hoplite",
		Sentence: "You gain bonus Power equal to 10% of your Armor.",
		Text:     "Unique Passive - Hoplite: You gain bonus Power equal to 10% of your Armor.",
		Parts: []content.TextPart{{Text: "Unique Passive", Color: "#9999FF"}, {Text: " - "}, {Text: "Hoplite", Color: "#FFFF99"},
			{Text: ": You gain bonus Power equal to 10% of your Armor."}}}
	for i := range c.Perks {
		p := &c.Perks[i]
		switch p.CatalogID {
		case idFervor:
			p.Modifiers = []string{"modifier_MediumPerk_ArmorToPower", "modifier_Test_NoLine"}
			p.Passives = []content.PerkPassive{hoplite}
		case idHaste:
			p.Modifiers = []string{"modifier_Test_Spark"}
			p.Passives = []content.PerkPassive{{Modifier: "modifier_Test_Spark", Label: "Passive", Sentence: "Spark line.",
				Text: "Passive - Spark line.", Parts: []content.TextPart{{Text: "Passive", Color: "#9999FF"}, {Text: " - Spark line."}}}}
		case idVanguard:
			p.Modifiers = []string{"modifier_PerkHandler_ProtectDistantAllies"}
			p.Passives = []content.PerkPassive{{Modifier: "modifier_PerkHandler_ProtectDistantAllies", Label: "Unique Passive",
				Name: "Vanguard", Sentence: "WITHHELD-LINE", Text: "Unique Passive - Vanguard: WITHHELD-LINE",
				Parts: []content.TextPart{{Text: "WITHHELD-LINE"}}}}
		}
	}
	return writeLoad(t, c)
}

// The read's passive lines: each listed stone's and Spark's as the content file has them (through the file), absent
// for a perk without any and for a whole content file from before LOADWEB7 (the editor then names the stone), the
// withheld stone's never.
func TestWebLoadoutsPassives(t *testing.T) {
	s, _ := webServer(t)
	user := siteAccount(t, s, "passive@example.com")
	old, _ := s.WebLoadouts(user)
	if j := mustJSON(t, old); strings.Contains(j, `"passives"`) {
		t.Errorf("passives from an older content file: %s", j)
	}
	s.Content = passiveContent(t)
	got, ref := s.WebLoadouts(user)
	if ref != nil {
		t.Fatal(ref)
	}
	j := mustJSON(t, got)
	if strings.Contains(j, "WITHHELD-LINE") || strings.Contains(j, "Vanguard") {
		t.Errorf("the withheld stone's line was delivered: %s", j)
	}
	for _, st := range got.Stones {
		switch st.ID {
		case idFervor:
			if len(st.Passives) != 1 || st.Passives[0].Text != "Unique Passive - Hoplite: You gain bonus Power equal to 10% of your Armor." ||
				st.Passives[0].Label != "Unique Passive" || st.Passives[0].Name != "Hoplite" || len(st.Passives[0].Parts) != 4 ||
				st.Passives[0].Parts[0] != (content.TextPart{Text: "Unique Passive", Color: "#9999FF"}) || len(st.Modifiers) != 2 {
				t.Errorf("Fervor %+v", st)
			}
			one, _ := json.Marshal(st)
			if !strings.Contains(string(one), `"passives":[{"modifier":"modifier_MediumPerk_ArmorToPower","label":"Unique Passive","name":"Hoplite","sentence":"You gain bonus Power equal to 10% of your Armor.","text":"Unique Passive - Hoplite: You gain bonus Power equal to 10% of your Armor.","parts":[{"t":"Unique Passive","c":"#9999FF"},{"t":" - "},{"t":"Hoplite","c":"#FFFF99"},{"t":": You gain bonus Power equal to 10% of your Armor."}]}]`) {
				t.Errorf("Fervor's JSON %s", one)
			}
		default:
			if one, _ := json.Marshal(st); st.Passives != nil || strings.Contains(string(one), `"passives"`) {
				t.Errorf("stone %s with passives: %s", st.Name, one)
			}
		}
	}
	for _, sp := range got.Sparks {
		if (sp.ID == idHaste) != (len(sp.Passives) == 1) || sp.ID == idHaste && sp.Passives[0].Text != "Passive - Spark line." {
			t.Errorf("Spark %+v", sp)
		}
	}
}
