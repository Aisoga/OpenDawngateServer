package gamecontent

// The launcher's pictures (LAUNCH6a) and its music (LOGINMUSIC): Start-Client takes the page's backdrops, the
// shapers' portraits and the login screen's music from the player's own copy into its own folder
// (Dawngate-Data\launcher\art), re-encoded for the page: the front end's main menu picture as the main page's
// backdrop, the custom game lobby's as the Starting screen's, each shaper's portrait at LauncherPortraitSize, the login
// music as Ogg Vorbis (wwvorbis). Never committed or shipped: the page has its plain look and no music without them
// (the first start, a copy that can't be read). art.json, written last, says what the folder holds and which copy it
// was made from; a folder without it is not used.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/wwvorbis"
)

// The launcher's art: the textures of build 854 it is made from and its files' names.
const (
	// LauncherBackdropTexture is the front end's main menu picture (FrontEndUI.gfx's FE_mainmenu_background, image 0x16,
	// 1366 x 768, in Battlegrounds.snap): the main page's backdrop.
	LauncherBackdropTexture = "UI/Scaleform/Battlegrounds/FrontEndUI_I16.dds"
	// LauncherStartingTexture is the custom game lobby's backdrop (CustomGameLobby_Source.gfx's image 1, 1920 x 1080, in
	// art.snap), the quieter rock: the Starting screen's.
	LauncherStartingTexture = "UI/Scaleform/CDN/swf/art/CustomGameLobby_Source_I1.dds"

	// LauncherMusicMedia is the login screen's music (Frontend_Music.bnk's event Play_Music_Login, its playlist's one
	// segment's one track: a stereo Wwise Vorbis WEM of 164.9 s, streamed from audio.snap): the launcher's music.
	LauncherMusicMedia = "Audio_Wwise/943882028.ogg"

	LauncherArtManifest = "art.json"
	LauncherBackdrop    = "backdrop.jpg"
	LauncherStarting    = "starting.jpg"
	LauncherPortraits   = "portraits" // <PlayerClass>.png
	LauncherMusic       = "login_music.ogg"
	// LauncherPortraitSize is a portrait's largest side (the game's 256 x 256 halved once: sharp at 52 px on a screen
	// scaled 200 %).
	LauncherPortraitSize = 128
	// LauncherArtFormat is art.json's format: a change of what is extracted or how makes every folder stale (2: the
	// login music).
	LauncherArtFormat = 2

	launcherJPEGQuality = 85
	launcherTextureMax  = 4096     // a texture's largest side read for the launcher
	launcherMusicMax    = 32 << 20 // the music's WEM read for the launcher
)

// LauncherClassRE is what a portrait's class may be (its file name without .png).
var LauncherClassRE = regexp.MustCompile(`\APC_[A-Za-z0-9_]{1,60}\z`)

// launcherBackground is the page's own background colour (--bg, #1d1a21): a texture's transparent part is laid on it
// before the JPEG, which has no alpha.
var launcherBackground = [3]int{0x1d, 0x1a, 0x21}

// LauncherPortrait is one shaper's portrait in the launcher's art.
type LauncherPortrait struct {
	Class string `json:"class"` // the PlayerClass ("PC_ShadowAssassin"); the file is portraits\<class>.png
	Title string `json:"title"` // the display name ("Kindra")
	// Keys are the names a skin package's skin.json may give its shaper by (skinc: the default skin's key, the display
	// name, the class without PC_), each lower case letters and digits only.
	Keys []string `json:"keys"`
}

// LauncherArtInfo is art.json.
type LauncherArtInfo struct {
	Format    int                `json:"format"`
	Stamp     string             `json:"stamp"` // LauncherArtStamp of the copy it was made from
	Backdrop  bool               `json:"backdrop"`
	Starting  bool               `json:"starting"`
	Music     bool               `json:"music"` // LauncherMusic
	Portraits []LauncherPortrait `json:"portraits"`
}

// PortraitFor is the class of the portrait a skin's shaper name (skin.json's shaper) or a shaper's title means
// ("" when none): matched on lower case letters and digits.
func (a *LauncherArtInfo) PortraitFor(name string) string {
	k := artKey(name)
	if k == "" || a == nil {
		return ""
	}
	for _, p := range a.Portraits {
		for _, pk := range p.Keys {
			if pk == k {
				return p.Class
			}
		}
	}
	return ""
}

// artKey is a name's lower case letters and digits.
func artKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if unicode.IsLetter(r) {
			return "" // a name outside ASCII matches nothing
		}
	}
	return b.String()
}

// LauncherArtStamp is what the launcher's art depends on in a copy: the format and the size and time of every game
// archive (the .snap files but the project's own zz_ ones, which the setup rewrites and which hold none of these
// pictures) and of the Locale package (the shapers' titles). It is cheap: a folder listing.
func LauncherArtStamp(gameDir string) (string, error) {
	data, err := DataDir(gameDir)
	if err != nil {
		return "", err
	}
	ents, err := os.ReadDir(data)
	if err != nil {
		return "", err
	}
	var lines []string
	add := func(name, file string) {
		if st, err := os.Stat(file); err == nil && st.Mode().IsRegular() {
			lines = append(lines, fmt.Sprintf("%s %d %d", strings.ToLower(name), st.Size(), st.ModTime().UnixNano()))
		}
	}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.EqualFold(filepath.Ext(n), ".snap") || strings.HasPrefix(strings.ToLower(n), "zz_") {
			continue
		}
		add(n, filepath.Join(data, n))
	}
	add(filepath.ToSlash(LocalePackage), filepath.Join(data, LocalePackage))
	sort.Strings(lines)
	h := sha256.New()
	fmt.Fprintf(h, "launcherart %d\n%s\n", LauncherArtFormat, strings.Join(lines, "\n"))
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}

// ReadLauncherArt reads dir's art.json; nil without one (or one of another format).
func ReadLauncherArt(dir string) *LauncherArtInfo {
	b, err := os.ReadFile(filepath.Join(dir, LauncherArtManifest))
	if err != nil || len(b) > 256<<10 {
		return nil
	}
	var a LauncherArtInfo
	if json.Unmarshal(b, &a) != nil || a.Format != LauncherArtFormat {
		return nil
	}
	ok := a.Portraits[:0]
	for _, p := range a.Portraits {
		if LauncherClassRE.MatchString(p.Class) {
			ok = append(ok, p)
		}
	}
	a.Portraits = ok
	return &a
}

// LauncherArtCurrent says whether dir holds the art of the copy at gameDir as this version makes it (art.json's
// stamp, every file it lists there).
func LauncherArtCurrent(gameDir, dir string) bool {
	a := ReadLauncherArt(dir)
	if a == nil {
		return false
	}
	stamp, err := LauncherArtStamp(gameDir)
	if err != nil || stamp != a.Stamp {
		return false
	}
	files := []string{}
	if a.Backdrop {
		files = append(files, LauncherBackdrop)
	}
	if a.Starting {
		files = append(files, LauncherStarting)
	}
	if a.Music {
		files = append(files, LauncherMusic)
	}
	for _, p := range a.Portraits {
		files = append(files, filepath.Join(LauncherPortraits, p.Class+".png"))
	}
	for _, f := range files {
		if st, err := os.Stat(filepath.Join(dir, f)); err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return false
		}
	}
	return true
}

// WriteLauncherArt makes the launcher's art in dir from the copy at gameDir (any form DataDir takes): the shapers'
// portraits from its content (Build), the two backdrops, the login music. art.json is removed first and written last,
// so a run that fails or is stopped (stop closed) leaves a folder the page doesn't use. A missing backdrop texture,
// portrait or music is left out (the page keeps its plain look for it, or stays silent); none of them at all is an
// error.
func WriteLauncherArt(gameDir, dir string, stop <-chan struct{}) (*LauncherArtInfo, error) {
	stamp, err := LauncherArtStamp(gameDir)
	if err != nil {
		return nil, err
	}
	c, err := Build(gameDir)
	if err != nil {
		return nil, err
	}
	data, _ := DataDir(gameDir)
	return writeLauncherArt(data, c.Shapers, stamp, dir, stop)
}

var errLauncherArtStopped = errors.New("gamecontent: the launcher's art: stopped")

func writeLauncherArt(data string, shapers []content.Shaper, stamp, dir string, stop <-chan struct{}) (*LauncherArtInfo, error) {
	stopped := func() bool {
		select {
		case <-stop:
			return true
		default:
			return false
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, LauncherPortraits), 0o755); err != nil {
		return nil, err
	}
	if err := os.Remove(filepath.Join(dir, LauncherArtManifest)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	d, err := depot.OpenData(data)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %w", err)
	}
	defer d.Close()
	a := &LauncherArtInfo{Format: LauncherArtFormat, Stamp: stamp, Portraits: []LauncherPortrait{}}
	var last error
	for _, bg := range []struct {
		src, file string
		set       *bool
	}{{LauncherBackdropTexture, LauncherBackdrop, &a.Backdrop}, {LauncherStartingTexture, LauncherStarting, &a.Starting}} {
		if stopped() {
			return nil, errLauncherArtStopped
		}
		b, err := textureJPEG(d, bg.src)
		if err == nil {
			err = writeFile(filepath.Join(dir, bg.file), b)
		}
		if err != nil {
			last = err
			os.Remove(filepath.Join(dir, bg.file))
			continue
		}
		*bg.set = true
	}
	if stopped() {
		return nil, errLauncherArtStopped
	}
	if b, err := launcherMusic(d); err != nil {
		last = err
		os.Remove(filepath.Join(dir, LauncherMusic))
	} else if err := writeFile(filepath.Join(dir, LauncherMusic), b); err != nil {
		last = err
		os.Remove(filepath.Join(dir, LauncherMusic))
	} else {
		a.Music = true
	}
	for _, s := range shapers {
		if stopped() {
			return nil, errLauncherArtStopped
		}
		if s.Portrait == "" || !d.Has(s.Portrait) || !LauncherClassRE.MatchString(s.Name) {
			continue
		}
		b, err := TexturePNG(d, s.Portrait, LauncherPortraitSize)
		if err == nil {
			err = writeFile(filepath.Join(dir, LauncherPortraits, s.Name+".png"), b)
		}
		if err != nil {
			last = err
			continue
		}
		a.Portraits = append(a.Portraits, LauncherPortrait{Class: s.Name, Title: s.Title, Keys: portraitKeys(s)})
	}
	if !a.Backdrop && !a.Starting && !a.Music && len(a.Portraits) == 0 {
		if last == nil {
			last = errors.New("none of its pictures and no music is in the copy")
		}
		return nil, fmt.Errorf("gamecontent: the launcher's art: %w", last)
	}
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFile(filepath.Join(dir, LauncherArtManifest), b); err != nil {
		return nil, err
	}
	return a, nil
}

// portraitKeys are the names a skin package may give a shaper by: the class without PC_ ("shadowassassin"), the
// display name ("kindra") and the portrait's hero folder ("salousthepenitent": the default skin's key where the
// class differs, as for Salous' PC_Penitent).
func portraitKeys(s content.Shaper) []string {
	var keys []string
	add := func(k string) {
		k = artKey(k)
		for _, have := range keys {
			if have == k {
				return
			}
		}
		if k != "" {
			keys = append(keys, k)
		}
	}
	add(strings.TrimPrefix(s.Name, "PC_"))
	add(s.Title)
	parts := strings.Split(strings.ReplaceAll(s.Portrait, `\`, "/"), "/")
	if len(parts) > 2 && strings.EqualFold(parts[0], "heroes") {
		add(parts[1])
	}
	return keys
}

// launcherMusic is the login music as Ogg Vorbis.
func launcherMusic(d *depot.Depot) ([]byte, error) {
	if !d.Has(LauncherMusicMedia) {
		return nil, fmt.Errorf("gamecontent: no %s", LauncherMusicMedia)
	}
	raw, err := d.Read(LauncherMusicMedia)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", LauncherMusicMedia, err)
	}
	if len(raw) > launcherMusicMax {
		return nil, fmt.Errorf("gamecontent: %s: %d bytes", LauncherMusicMedia, len(raw))
	}
	b, err := wwvorbis.ToOgg(raw)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", LauncherMusicMedia, err)
	}
	return b, nil
}

// textureJPEG is an archive's texture as a JPEG (its transparent part laid on the page's background colour).
func textureJPEG(d *depot.Depot, src string) ([]byte, error) {
	raw, err := d.Read(src)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", src, err)
	}
	info, err := dds.ReadInfo(raw)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", src, err)
	}
	if info.W < 1 || info.H < 1 || info.W > launcherTextureMax || info.H > launcherTextureMax {
		return nil, fmt.Errorf("gamecontent: %s: %d x %d pixels", src, info.W, info.H)
	}
	w, h, rgba, err := dds.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", src, err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i+3 < len(rgba) && i+3 < len(img.Pix); i += 4 {
		al := int(rgba[i+3])
		for c := 0; c < 3; c++ {
			img.Pix[i+c] = byte((int(rgba[i+c])*al + launcherBackground[c]*(255-al) + 127) / 255)
		}
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: launcherJPEGQuality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
