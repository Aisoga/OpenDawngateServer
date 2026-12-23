package gamecontent

import (
	"bytes"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/testgame"
)

// rect is a w x h RGBA picture of one colour.
func rect(w, h int, r, g, b, a byte) []byte {
	px := make([]byte, 0, w*h*4)
	for i := 0; i < w*h; i++ {
		px = append(px, r, g, b, a)
	}
	return px
}

// launcherArtGame is a made-up copy for the launcher's art: the main menu's picture (64 x 32, half of it transparent),
// no lobby picture, Kindra's portrait (256-px DXT5) in her own archive, one of ours (zz_) beside them.
func launcherArtGame(t *testing.T) (game, data string, shapers []content.Shaper) {
	t.Helper()
	game = t.TempDir()
	data = filepath.Join(game, "game", "Data")
	os.MkdirAll(filepath.Join(data, "Locale", "en-us"), 0o755)
	os.WriteFile(filepath.Join(data, AssetDataSnap), testgame.Snap(nil), 0o644)
	os.WriteFile(filepath.Join(data, LocalePackage), []byte("locale"), 0o644)
	px := rect(64, 32, 200, 100, 50, 255)
	for i := 0; i < 64*16*4; i += 4 {
		px[i+3] = 0 // the top half transparent: laid on the page's colour
	}
	bg, err := dds.Encode(64, 32, px, "argb", 1)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(data, "Battlegrounds.snap"), testgame.Snap([]testgame.SnapFile{
		{Name: "ui/scaleform/battlegrounds/frontendui_i16.dds", Data: bg}}), 0o644)
	os.WriteFile(filepath.Join(data, "ShadowAssassin.snap"), testgame.Snap([]testgame.SnapFile{
		{Name: "Heroes/ShadowAssassin/default/ui/Textures/shadowassassin_portrait.dds", Data: ddsOf(t, 256, "dxt5", square(256, 10, 20, 200, 255))}}), 0o644)
	os.WriteFile(filepath.Join(data, "zz_Ours.snap"), testgame.Snap(nil), 0o644)
	shapers = []content.Shaper{
		{Name: "PC_ShadowAssassin", Title: "Kindra", Portrait: "Heroes/ShadowAssassin/default/ui/Textures/shadowassassin_portrait.dds"},
		{Name: "PC_Penitent", Title: "Salous", Portrait: "Heroes/Salousthepenitent/default/ui/Textures/Penitent_portrait.dds"},
		{Name: "PC_Weaver"},
		{Name: "../PC_Bad", Title: "Bad", Portrait: "Heroes/ShadowAssassin/default/ui/Textures/shadowassassin_portrait.dds"},
	}
	return game, data, shapers
}

// The launcher's art from a made-up copy: the backdrop as a JPEG of the texture's size (its transparent part on the
// page's colour), the missing lobby picture and a portrait without its texture left out, a bad class name refused,
// Kindra's portrait halved to 128 px and known by her class, her name and her hero folder; art.json written last and
// read back; current until a game archive changes (not when one of ours does); a stopped run leaves no art.json; a
// copy without any of the pictures is an error.
func TestWriteLauncherArt(t *testing.T) {
	game, data, shapers := launcherArtGame(t)
	dir := filepath.Join(t.TempDir(), "launcher", "art")
	if LauncherArtCurrent(game, dir) {
		t.Fatal("current before")
	}
	stamp, err := LauncherArtStamp(game)
	if err != nil || len(stamp) != 32 {
		t.Fatalf("stamp %q %v", stamp, err)
	}
	a, err := writeLauncherArt(data, shapers, stamp, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Backdrop || a.Starting || a.Music || len(a.Portraits) != 1 || a.Portraits[0].Class != "PC_ShadowAssassin" {
		t.Fatalf("%+v", a)
	}
	if got := strings.Join(a.Portraits[0].Keys, ","); got != "shadowassassin,kindra" {
		t.Errorf("keys %s", got)
	}
	for name, want := range map[string]string{"Kindra": "PC_ShadowAssassin", "shadow_assassin": "PC_ShadowAssassin",
		"KINDRA": "PC_ShadowAssassin", "salous": "", "": "", "kïndra": ""} {
		if got := a.PortraitFor(name); got != want {
			t.Errorf("PortraitFor(%q) = %q, want %q", name, got, want)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, LauncherBackdrop))
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 32 {
		t.Fatalf("backdrop %v %v", err, img)
	}
	r0, g0, b0, _ := img.At(10, 4).RGBA()  // transparent: the page's #1d1a21
	r1, g1, b1, _ := img.At(10, 24).RGBA() // opaque: the texture's colour
	near := func(v uint32, want int) bool { d := int(v>>8) - want; return d > -8 && d < 8 }
	if !near(r0, 0x1d) || !near(g0, 0x1a) || !near(b0, 0x21) || !near(r1, 200) || !near(g1, 100) || !near(b1, 50) {
		t.Errorf("backdrop pixels %d %d %d / %d %d %d", r0>>8, g0>>8, b0>>8, r1>>8, g1>>8, b1>>8)
	}
	if _, err := os.Stat(filepath.Join(dir, LauncherStarting)); err == nil {
		t.Error("a Starting picture without its texture")
	}
	if _, err := os.Stat(filepath.Join(dir, LauncherMusic)); err == nil {
		t.Error("music without its WEM")
	}
	p, _ := os.ReadFile(filepath.Join(dir, LauncherPortraits, "PC_ShadowAssassin.png"))
	if cfg, err := png.DecodeConfig(bytes.NewReader(p)); err != nil || cfg.Width != LauncherPortraitSize || cfg.Height != LauncherPortraitSize {
		t.Errorf("portrait %+v %v", cfg, err)
	}
	if ents, _ := os.ReadDir(filepath.Join(dir, LauncherPortraits)); len(ents) != 1 {
		t.Errorf("%d portrait files", len(ents))
	}
	if r := ReadLauncherArt(dir); r == nil || r.Stamp != stamp || !r.Backdrop || len(r.Portraits) != 1 {
		t.Fatalf("ReadLauncherArt %+v", r)
	}
	if !LauncherArtCurrent(game, dir) {
		t.Fatal("not current after writing")
	}
	// our own archive changes: still current; a game archive changes: stale; a listed file gone: stale
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(data, "zz_Ours.snap"), later, later)
	if !LauncherArtCurrent(game, dir) {
		t.Error("a zz_ archive made the art stale")
	}
	os.Chtimes(filepath.Join(data, "Battlegrounds.snap"), later, later)
	if LauncherArtCurrent(game, dir) {
		t.Error("current after a game archive changed")
	}
	stamp2, _ := LauncherArtStamp(game)
	if _, err := writeLauncherArt(data, shapers, stamp2, dir, nil); err != nil || !LauncherArtCurrent(game, dir) {
		t.Fatalf("again: %v", err)
	}
	os.Remove(filepath.Join(dir, LauncherPortraits, "PC_ShadowAssassin.png"))
	if LauncherArtCurrent(game, dir) {
		t.Error("current without a listed portrait")
	}
	// a stopped run: art.json removed, not written
	stop := make(chan struct{})
	close(stop)
	if _, err := writeLauncherArt(data, shapers, stamp2, dir, stop); err == nil {
		t.Error("a stopped run succeeded")
	}
	if ReadLauncherArt(dir) != nil {
		t.Error("a stopped run left art.json")
	}
	// a manifest of another format or with a bad class isn't used as it is
	os.WriteFile(filepath.Join(dir, LauncherArtManifest), []byte(`{"format":1}`), 0o644)
	if ReadLauncherArt(dir) != nil {
		t.Error("format 1 read")
	}
	os.WriteFile(filepath.Join(dir, LauncherArtManifest), []byte(`{"format":2,"portraits":[{"class":"..\\x"},{"class":"PC_A"}]}`), 0o644)
	if r := ReadLauncherArt(dir); r == nil || len(r.Portraits) != 1 || r.Portraits[0].Class != "PC_A" {
		t.Errorf("bad class kept: %+v", r)
	}
	// nothing of the art in the copy
	os.Remove(filepath.Join(data, "Battlegrounds.snap"))
	if _, err := writeLauncherArt(data, shapers[1:], stamp2, filepath.Join(t.TempDir(), "art"), nil); err == nil {
		t.Error("no picture at all is no error")
	}
}

// Build 854's launcher art: both backdrops (1366 x 768 and 1920 x 1080), a portrait for every released shaper at
// 128 px, Kindra's by her name and Salous' by his default skin's key, the login music as Ogg Vorbis; current at once
// after, stale without the music's file; skipped without the game.
func TestWriteLauncherArtGame(t *testing.T) {
	game := testgame.Dir(t)
	dir := filepath.Join(t.TempDir(), "art")
	t0 := time.Now()
	a, err := WriteLauncherArt(game, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("WriteLauncherArt: %d portraits in %v", len(a.Portraits), time.Since(t0))
	for f, want := range map[string][2]int{LauncherBackdrop: {1366, 768}, LauncherStarting: {1920, 1080}} {
		b, _ := os.ReadFile(filepath.Join(dir, f))
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width != want[0] || cfg.Height != want[1] {
			t.Errorf("%s: %+v %v", f, cfg, err)
		}
		t.Logf("%s: %d bytes", f, len(b))
	}
	if !a.Backdrop || !a.Starting || !a.Music || len(a.Portraits) < 35 {
		t.Errorf("%+v", a)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, LauncherMusic)); len(b) < 2<<20 || string(b[:4]) != "OggS" || !bytes.Contains(b[:200], []byte("\x01vorbis")) {
		t.Errorf("%s: %d bytes", LauncherMusic, len(b))
	} else {
		t.Logf("%s: %d bytes", LauncherMusic, len(b))
	}
	for _, p := range a.Portraits {
		b, _ := os.ReadFile(filepath.Join(dir, LauncherPortraits, p.Class+".png"))
		if cfg, err := png.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width != 128 || cfg.Height != 128 {
			t.Errorf("%s: %+v %v", p.Class, cfg, err)
		}
	}
	if a.PortraitFor("Kindra") != "PC_ShadowAssassin" || a.PortraitFor("salousthepenitent") != "PC_Penitent" {
		t.Errorf("Kindra %q, Salous %q", a.PortraitFor("Kindra"), a.PortraitFor("salousthepenitent"))
	}
	t0 = time.Now()
	if !LauncherArtCurrent(game, dir) {
		t.Error("not current")
	}
	t.Logf("LauncherArtCurrent: %v", time.Since(t0))
	os.Remove(filepath.Join(dir, LauncherMusic))
	if LauncherArtCurrent(game, dir) {
		t.Error("current without the music")
	}
}
