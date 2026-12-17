package moviepatch

// The login without a form (Start-Client's launcher mode, M38): the login movie with our cover class
// (client_ui/loginauto, loginauto_tags.hex) instead of the server picker's, in the same added archive
// game\Data\zz_ServerPicker.snap (so a setup of any release either keeps or removes the one archive that replaces the
// movie, never two), and the cover's status file in it (LoginStatusPath), which the setup writes as off and
// Start-Client writes in place before the game starts (WriteLoginStatus): the server's display name and the login
// name, never a password. re/scripts/patch_login_movie.py has the same functions (login_status, write_login_status).

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"dawngate/server/internal/setup/snap"
)

// LoginAutoTags are the cover's four tags: DefineSprite 2000, DoABC (the class), SymbolClass 2000 -> LoginAuto,
// PlaceObject3 of 2000 at depth 2000 without an instance name (the picker's character and depth: it replaces it).
var LoginAutoTags = mustHex(loginAutoTagsHex)

//go:embed loginauto_tags.hex
var loginAutoTagsHex string

// LoginStatusPath is the cover's status file in the archive, which client_ui/loginauto/LoginAuto.as reads as
// LoginScreen/dglogin.json. The file (UTF-8, LF, tab-separated):
//
//	dawngate-login	1
//	on	1                launcher mode (without it the class does nothing: the setup's default)
//	server	<name>       the server's display name
//	name	<login>      the login name
//	end
//
// padded with line ends to LoginStatusSize and stored as Snappy literals only, so Start-Client can write it in place
// while the game has the archive mounted (the map list's way, maplist.go).
const LoginStatusPath = "UI/Scaleform/LoginScreen/dglogin.json"

// LoginStatusSize is the status file's fixed size.
const LoginStatusSize = 1 << 10

// loginStatusMax caps each name in the status file (in runes).
const loginStatusMax = 64

// LoginAuto is the login screen's cover (Start-Client's launcher mode; Setup.LoginAuto).
var LoginAuto = Spec{What: "the login without a form", Source: Source, Rel: Rel, MoviePath: MoviePath, Class: "LoginAuto",
	CharID: CharID, Depth: Depth, Tags: LoginAutoTags,
	Extra: []snap.File{{Name: LoginStatusPath, Data: LoginStatus(false, "", ""), Literals: true}}}

// statusText is a name as the status file holds it: control characters and tabs as spaces, trimmed, at most
// loginStatusMax runes.
func statusText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, " "))
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > loginStatusMax {
		s = strings.TrimSpace(string(r[:loginStatusMax]))
	}
	return s
}

// LoginStatus is the status file's bytes: on (launcher mode) with the server's display name and the login name
// (cleaned: statusText), else the setup's default that leaves the class idle. It never holds the "notes" line (a
// player's cover logs nothing): only LoginStatusNotes, behind Start-Client's test hook, writes it.
func LoginStatus(on bool, server, name string) []byte {
	return LoginStatusNotes(on, false, server, name)
}

// LoginStatusNotes is LoginStatus with the test-only line "notes 1" when notes (and on): the cover then notes its facts
// in the game's log as loads of files that don't exist, each a FileDepot.cpp 138 assert line (LAUNCH4b's off-screen
// evidence; Start-Client --test-login-notes only, never in a player's game).
func LoginStatusNotes(on, notes bool, server, name string) []byte {
	var b strings.Builder
	b.WriteString("dawngate-login\t1\n")
	if on {
		b.WriteString("on\t1\nserver\t" + statusText(server) + "\nname\t" + statusText(name) + "\n")
		if notes {
			b.WriteString("notes\t1\n")
		}
	}
	b.WriteString("end\n")
	return []byte(b.String() + strings.Repeat("\n", LoginStatusSize-b.Len()))
}

// ErrLoginStatusLayout says the copy's zz_ServerPicker.snap holds no status file of the fixed layout (the picker's
// archive, or none: the setup in launcher mode writes it).
var ErrLoginStatusLayout = errors.New("no login status of the fixed layout (the setup in launcher mode writes it)")

// loginStatusEntry finds the status file's entry in an archive and checks its layout: a literals-only block of
// LoginStatusSize.
func loginStatusEntry(a *snap.Archive) (snap.Entry, error) {
	want := len(snap.EncodeLiterals(make([]byte, LoginStatusSize)))
	for _, e := range a.Entries {
		if e.Name == LoginStatusPath {
			if e.Stored() || e.Size != LoginStatusSize || int(e.StoredSize) != want || int(e.Offset)+want > len(a.Data) {
				return e, ErrLoginStatusLayout
			}
			return e, nil
		}
	}
	return snap.Entry{}, ErrLoginStatusLayout
}

// LoginStatusOnly says whether have is the cover's archive want with nothing but another status in it (the one
// Start-Client wrote for the last game).
func LoginStatusOnly(have, want []byte) bool {
	if len(have) != len(want) || bytes.Equal(have, want) {
		return false
	}
	a, err := snap.Parse(want)
	if err != nil {
		return false
	}
	e, err := loginStatusEntry(a)
	if err != nil {
		return false
	}
	end := int(e.Offset) + int(e.StoredSize)
	return bytes.Equal(have[:e.Offset], want[:e.Offset]) && bytes.Equal(have[end:], want[end:])
}

// LoginStatusArchive is the path of the copy's archive that holds the status file (the copy holds game\Data).
func LoginStatusArchive(copy string) string {
	return filepath.Join(copy, filepath.FromSlash(LoginAuto.Rel))
}

// WriteLoginStatus writes the status file into the copy's zz_ServerPicker.snap in place (only the entry's bytes, the
// layout unchanged). It reports whether the bytes changed; ErrLoginStatusLayout (or a file error) leaves the file as it
// was.
func WriteLoginStatus(copy string, on bool, server, name string) (bool, error) {
	return WriteLoginStatusNotes(copy, on, false, server, name)
}

// WriteLoginStatusNotes is WriteLoginStatus with LoginStatusNotes's test-only notes line.
func WriteLoginStatusNotes(copy string, on, notes bool, server, name string) (bool, error) {
	path := LoginStatusArchive(copy)
	a, err := snap.Open(path)
	if err != nil {
		return false, err
	}
	e, err := loginStatusEntry(a)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	payload := snap.EncodeLiterals(LoginStatusNotes(on, notes, server, name))
	if bytes.Equal(a.Raw(e), payload) {
		return false, nil
	}
	w, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false, err
	}
	_, err = w.WriteAt(payload, int64(e.Offset))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err == nil, err
}
