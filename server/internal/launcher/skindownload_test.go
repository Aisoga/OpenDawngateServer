package launcher

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/fire"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/moviepatch"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/tdf"
)

// SKINFALL5 through a real server: a front with skin downloads off says so in the login's session hello (version 6),
// with the copy's skins as its record names them; the gateway's session line and the front's log both show it.
func TestFrontSkinDownloadsOff(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.50's and 127.0.9.52's ports")
	}
	lockAddresses(t)
	port, srvLogs := serveTunnelLogged(t, frontServerA)
	l := setup.Layout{Root: t.TempDir()}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bm.Add(Bookmark{Tag: "a", Address: frontServerA, GatewayPort: port}); err != nil {
		t.Fatal(err)
	}
	_, tlsCfg, err := tunnelCertSet(l, frontLocal, false)
	if err != nil {
		t.Fatal(err)
	}
	logDir := t.TempDir()
	lf, err := os.Create(filepath.Join(logDir, "front.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	f := &Front{Log: logging.New(lf), Layout: l, Bookmarks: bm, TunnelIP: net.ParseIP(frontLocal), RedirectorTLS: tlsCfg,
		ConnectTimeout: 3 * time.Second, ProbeTimeout: time.Second, SkinDownloadsOff: true}
	if err := f.Start(); err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	copyDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(copyDir, "game", "Data"), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := snap.Pack([]snap.File{{Name: moviepatch.MatchOptions.MoviePath, Data: []byte("a made-up movie")},
		{Name: moviepatch.MapListPath, Data: moviepatch.MapList(moviepatch.ExtraMaps), Literals: true}})
	if err := os.WriteFile(moviepatch.MapListArchive(copyDir), archive, 0o644); err != nil {
		t.Fatal(err)
	}
	ver := sha256.Sum256([]byte("own"))
	if err := skinset.WriteCopy(copyDir, skinset.Set{Skins: []skinset.Skin{{Name: "kindra_own", Version: hex.EncodeToString(ver[:])}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.WriteServerList(copyDir); err != nil {
		t.Fatal(err)
	}
	g := fakeGame{t: t}
	g.redirect()
	c := g.dial(DefaultFrontPorts.Blaze)
	defer c.Close()
	g.start(c)
	for i, want := range []uint16{FrontErrNewKey, 0} { // confirm the new key, then the login
		body := tdf.NewWriter().String("MAIL", "alex#a").String("PASS", "dawngate1").String("TOKN", "").Int("TYPE", 0).Bytes()
		rep := g.call(c, 1, 0x28, uint32(2+i), body)
		if (want != 0 && (rep.Type != fire.ErrorReply || rep.Error != want)) || (want == 0 && rep.Type != fire.Reply) {
			t.Fatalf("login %d: %v %#x\n%s", i, rep.Type, rep.Error, readLogs(t, logDir))
		}
	}
	short := hex.EncodeToString(ver[:8])
	waitLog(t, logDir, "its skins named: kindra_own "+short+" (skin downloads off, said in the hello)", 0)
	waitLog(t, srvLogs, "skins kindra_own "+short+"; skin downloads off", 0)
}

// SKINFALL5: skin_download = off is the player's whole choice about custom skins. The switch reads on (the default,
// also auto) or off (the flag wins over Start-Client.ini; anything else stops the start); off has no delivery and
// says so; the player copy's set (and This PC's host copy's, the same call) then holds only the player's own packages:
// a server's delivered package is left out with the switch's reason and stays on disk, and turning downloads on again
// brings the server's set back.
func TestSkinDownloadsOff(t *testing.T) {
	for _, tc := range []struct {
		flag, ini string
		on        bool
		bad       bool
	}{{"", "", true, false}, {"", "on", true, false}, {"", "auto", true, false}, {"", " OFF ", false, false},
		{"on", "off", true, false}, {"off", "on", false, false}, {"", "never", false, true}} {
		on, err := skinDownloadOn(tc.flag, Config{SkinDownloadKey: tc.ini})
		if on != tc.on || (err != nil) != tc.bad {
			t.Errorf("flag %q, ini %q: %v %v", tc.flag, tc.ini, on, err)
		}
	}
	exe := t.TempDir()
	if sd, why, err := skinDownloadSetting("off", nil, exe, nil); sd != nil || err != nil ||
		!strings.HasPrefix(why, "skin delivery off (skin_download = off): the game holds only your own skin packages") {
		t.Errorf("off: %v %q %v", sd, why, err)
	}

	// a skins folder: a server's delivered kindra_kit (named by last_server.txt) and the player's own kindra_own
	dir := SkinsDir(exe)
	for _, n := range []string{"kindra_kit", "kindra_own"} {
		if err := os.MkdirAll(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	v := strings.Repeat("a", 64)
	const server = "A (127.0.0.4)"
	m := skinset.Marker{Server: server, Skin: "kindra_kit", Package: v, Version: v}
	if err := os.WriteFile(filepath.Join(dir, "kindra_kit", skinset.MarkerFile), skinset.MarkerText(m, time.Now()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := skinset.WriteServer(dir, skinset.Set{Server: server, Skins: []skinset.Skin{{Name: "kindra_kit", Version: v}}}); err != nil {
		t.Fatal(err)
	}
	base := func(sel *skinset.Selection) string {
		var out []string
		for _, d := range sel.Dirs {
			out = append(out, filepath.Base(d))
		}
		return strings.Join(out, ",")
	}
	for _, step := range []struct {
		what      string
		downloads bool
		want      string
	}{{"on", true, "kindra_kit,kindra_own"}, {"off", false, "kindra_own"}, {"on again", true, "kindra_kit,kindra_own"}} {
		d, sel, err := PlayerSkinSetup(exe, step.downloads)
		if err != nil || d != dir || base(sel) != step.want {
			t.Errorf("%s: %q %s %v", step.what, d, base(sel), err)
			continue
		}
		if step.downloads && (sel.Server != server || sel.Want["kindra_kit"] != v) {
			t.Errorf("%s: server %q want %v", step.what, sel.Server, sel.Want)
		}
		if !step.downloads && (sel.Server != "" || len(sel.Left) != 1 || sel.Left[0].Name != "kindra_kit" ||
			!strings.Contains(sel.Left[0].Why, "skin downloads are off (skin_download = off)")) {
			t.Errorf("off: server %q left %+v", sel.Server, sel.Left)
		}
		if _, ok, err := skinset.Delivered(filepath.Join(dir, "kindra_kit")); !ok || err != nil {
			t.Errorf("%s: the delivered package left the folder (%v)", step.what, err)
		}
	}
}
