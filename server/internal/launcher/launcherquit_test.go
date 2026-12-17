package launcher

import (
	"strings"
	"testing"
	"time"
)

// The game sends Authentication::logout both when it quits and when the player logs out in it. Quitting the game
// must not end the login: only what follows the logout tells the two apart (launcheraccount.go).
//
//	quit          logout, then the process ends               the login stays (also "Stay logged in")
//	log out       logout, then a login, refused by the front  the login ends (a kept one on the server too)
//	AFK kick      as log out (the client logs itself out and comes back to its login)
//	a hang        logout, then nothing: closed after the grace  the login stays
//	a crash       logout, then a crash's exit code             told as a crash; the login stays
func TestLauncherQuitKeepsLogin(t *testing.T) {
	const pw = "made-up-pw-quit"
	logout := LauncherEvent{Kind: LauncherLogout, Server: "a"}
	refused := LauncherEvent{Kind: LauncherRefused, Code: FrontErrLoggedOut, Front: true}
	passed := LauncherEvent{Kind: LauncherLoggedIn, Server: "a"}
	console := func(r *loginRig) string {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.console.String()
	}

	// --- without "Stay logged in": the run's login (the password in memory)
	r := newLoginRig(t)
	g := r.play(pw)
	r.app.loginEvent(passed)
	r.app.loginEvent(logout)
	if st := r.app.State(); st.Account == nil || st.State != launcherInGame || st.Exit != "" {
		t.Fatalf("right after the game's logout: %+v", st)
	}
	g.end(0) // the game's own quit
	st := r.waitState(launcherMain)
	if st.Exit != "The game ended." || st.Error != "" || st.Account == nil || st.Account.Name != "kara" {
		t.Fatalf("after a quit: exit %q, error %q, account %+v", st.Exit, st.Error, st.Account)
	}
	if !strings.Contains(console(r), "the login on a stays") {
		t.Errorf("the console doesn't say the login stays:\n%s", console(r))
	}
	// Play again without typing: the same login goes to the front again
	if err := r.app.Play(); err != nil {
		t.Fatalf("Play after a quit: %v", err)
	}
	r.waitState(launcherInGame)
	r.logins.mu.Lock()
	set, forgets := append([]string(nil), r.logins.set...), r.logins.forgets
	r.logins.mu.Unlock()
	if len(set) != 2 || set[1] != "kara "+pw || forgets != 0 {
		t.Errorf("the second game's login: %d handed over, %d forgotten", len(set), forgets)
	}
	// this game: the menu's Log out (or the AFK kick): the game comes back to its login, which the front refuses
	g = r.game(1)
	r.app.loginEvent(passed)
	r.app.loginEvent(logout)
	r.app.loginEvent(refused)
	st = r.waitState(launcherMain)
	if st.Exit != textLoggedOut || st.Error != "" || st.Account != nil || g.closes != 1 {
		t.Errorf("after a log out: exit %q, error %q, account %+v, closes %d", st.Exit, st.Error, st.Account, g.closes)
	}
	if err := r.app.Play(); err == nil || !strings.Contains(err.Error(), "Log in to") {
		t.Errorf("Play after a log out: %v", err)
	}

	// --- with "Stay logged in"
	r = newLoginRig(t)
	fk := &fakeKept{fakeLogins: r.logins, kept: map[string]string{}, check: LoginCheck{OK: true, Persona: "Kara", Kept: true}}
	r.app.logins = fk
	if err := r.app.Login("a", "kara", pw, true); err != nil {
		t.Fatal(err)
	}
	ended := func() int {
		fk.kmu.Lock()
		defer fk.kmu.Unlock()
		return len(fk.ended)
	}
	for i := 0; i < 2; i++ { // two games ended by their own Quit: the kept login is used for each and never ended
		if err := r.app.Play(); err != nil {
			t.Fatalf("Play %d with the kept login: %v", i+1, err)
		}
		r.waitState(launcherInGame)
		r.app.loginEvent(passed)
		r.app.loginEvent(logout)
		r.game(i).end(0)
		if st := r.waitState(launcherMain); st.Account == nil || !st.Account.Kept || st.Exit != "The game ended." {
			t.Fatalf("after quit %d with the kept login: %+v, exit %q", i+1, st.Account, st.Exit)
		}
	}
	time.Sleep(30 * time.Millisecond) // a wrong Log out of the kept login would run in its own goroutine
	fk.kmu.Lock()
	used, kept := len(fk.used), fk.kept["a"]
	fk.kmu.Unlock()
	if ended() != 0 || used != 2 || kept != "kara" {
		t.Fatalf("the kept login after two quits: ended %d times, used %d times, kept %q", ended(), used, kept)
	}
	// the launcher restarted: the kept login is the account again (the file was never deleted)
	r2 := newLoginRig(t)
	fk2 := &fakeKept{fakeLogins: r2.logins, kept: map[string]string{"a": kept}, check: fk.check}
	r2.app.logins = fk2
	if st := r2.app.State(); st.Account == nil || !st.Account.Kept || st.Account.Name != "kara" {
		t.Errorf("the next start after a quit: %+v", st.Account)
	}
	// a third game: the menu's Log out ends the kept login on the server and here, and it isn't taken up again
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	r.app.loginEvent(passed)
	r.app.loginEvent(logout)
	if ended() != 0 {
		t.Error("the game's logout alone ended the kept login")
	}
	r.app.loginEvent(refused)
	st = r.waitState(launcherMain)
	deadline := time.Now().Add(3 * time.Second)
	for ended() != 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if ended() != 1 || st.Exit != textLoggedOut || st.Account != nil || r.app.State().Account != nil {
		t.Errorf("a log out with the kept login: ended %d times, exit %q, account %+v", ended(), st.Exit, st.Account)
	}

	// --- the edges
	old := relogoutGrace
	relogoutGrace = 60 * time.Millisecond
	t.Cleanup(func() { relogoutGrace = old })
	// the game hangs after its logout: closed after the grace; it never came back to its login, so the login stays
	r = newLoginRig(t)
	g = r.play(pw)
	r.app.loginEvent(passed)
	r.app.loginEvent(logout)
	if st := r.waitState(launcherMain); st.Exit != "The game was closed." || st.Account == nil || g.closes != 1 {
		t.Errorf("a hang after the logout: exit %q, account %+v, closes %d", st.Exit, st.Account, g.closes)
	}
	// Play pressed again at once after a quit: the first game's grace must not close the second
	g = r.play(pw)
	r.app.loginEvent(passed)
	r.app.loginEvent(logout)
	g.end(0)
	r.waitState(launcherMain)
	if err := r.app.Play(); err != nil {
		t.Fatalf("Play right after a quit: %v", err)
	}
	r.waitState(launcherInGame)
	next := r.game(2)
	time.Sleep(3 * relogoutGrace)
	if st := r.app.State(); st.State != launcherInGame || next.closes != 0 {
		t.Errorf("the game after a quick Play: state %s, closes %d", st.State, next.closes)
	}
	// a crash just after the logout: told as a crash, the login stays
	r.app.loginEvent(passed)
	r.app.loginEvent(logout)
	next.end(0xC0000005)
	if st := r.waitState(launcherMain); st.Exit != "The game crashed (code 0xC0000005)." || st.Account == nil {
		t.Errorf("a crash after the logout: exit %q, account %+v", st.Exit, st.Account)
	}
	// the launcher is closed between the logout and what follows: nothing was ended, so the kept login is there at the
	// next start
	r = newLoginRig(t)
	fk = &fakeKept{fakeLogins: r.logins, kept: map[string]string{}, check: LoginCheck{OK: true, Persona: "Kara", Kept: true}}
	r.app.logins = fk
	if err := r.app.Login("a", "kara", pw, true); err != nil {
		t.Fatal(err)
	}
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	r.app.loginEvent(passed)
	r.app.loginEvent(logout)
	r.app.Quit("the test closes the launcher")
	select {
	case <-r.app.Quitting():
	case <-time.After(8 * time.Second):
		t.Fatal("the launcher didn't quit")
	}
	time.Sleep(2 * relogoutGrace)
	fk.kmu.Lock()
	n, keptNow := len(fk.ended), fk.kept["a"]
	fk.kmu.Unlock()
	if n != 0 || keptNow != "kara" {
		t.Errorf("the launcher closed after the game's logout: the kept login ended %d times, kept %q", n, keptNow)
	}
}
