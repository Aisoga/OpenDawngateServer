package launcher

import (
	"errors"
	"fmt"
	"strings"

	"dawngate/server/internal/tunnel"
)

// The front's side of the launcher (LAUNCH1): the page's server list, add, remove and the key's review run on the
// front's own probe, list and trust (launcherServers), and Play hands the front the selected server and the copy's
// skins without writing the login screen's server list (the copy has no picker in launcher mode).

func (f *Front) launcherStatuses() []serverStatus { return f.statuses() }

func (f *Front) launcherList() []Bookmark { return f.Bookmarks.List() }

func (f *Front) launcherFind(tag string) (Bookmark, bool) {
	b, ok := f.Bookmarks.Find(tag)
	return b, ok && b.Tag == tag
}

// launcherServedKey is the whole key a server's last probe saw ("": none).
func (f *Front) launcherServedKey(b Bookmark) string {
	f.probeMu.Lock()
	defer f.probeMu.Unlock()
	r, ok := f.probes[b.Gateway()]
	if !ok || !r.reachable || r.pin.IsZero() {
		return ""
	}
	return r.pin.String()
}

// launcherAdd adds a server once its gateway answers a probe (as the picker's ADD); a server in the list already is
// that server. name "" names it by its address.
func (f *Front) launcherAdd(address, name string) (Bookmark, error) {
	spec := strings.TrimSpace(address)
	if n := strings.TrimSpace(name); n != "" {
		spec += "=" + n
	}
	b, err := parseAdd(spec)
	if err != nil {
		return b, err
	}
	for _, old := range f.Bookmarks.List() {
		if strings.EqualFold(old.Address, b.Address) && old.Tag != ThisPCTag {
			f.logf("add %s on the launcher's page: in the list already as %s", b.Address, old.Tag)
			return old, nil
		}
	}
	r := f.probe(b, f.ConnectTimeout)
	if !r.reachable {
		if r.problem != nil {
			return b, fmt.Errorf("%s: %s", b.Gateway(), r.problem.msg)
		}
		return b, fmt.Errorf("%s doesn't answer", b.Gateway())
	}
	added, err := f.Bookmarks.Add(b)
	if err != nil {
		return b, err
	}
	f.logf("added %s (%s, %q) to the server list on the launcher's page", added.Tag, added.Gateway(), added.Name)
	return added, nil
}

// launcherRemove removes a server (ErrFixed for This PC, ErrNoBookmark for none).
func (f *Front) launcherRemove(tag string) (Bookmark, error) {
	if b, ok := f.launcherFind(tag); !ok || b.Tag == ThisPCTag {
		if ok {
			return b, ErrFixed
		}
		return Bookmark{}, ErrNoBookmark
	}
	b, err := f.Bookmarks.Remove(tag)
	if err == nil {
		f.logf("removed %s (%s) from the server list on the launcher's page", b.Tag, b.Gateway())
	}
	return b, err
}

// launcherTrust trusts the key the page showed for a server (the page's Review, as the sign-up page's confirmation,
// front_pages.go confirmKey): only when a fresh probe still shows that key, and only a new one. It returns the key's
// fingerprint.
func (f *Front) launcherTrust(tag, key string) (string, error) {
	b, ok := f.launcherFind(tag)
	if !ok {
		return "", callErr(404, "No server %q in the list.", capText(tag, 20))
	}
	pin, err := tunnel.ParsePin(key)
	if err != nil {
		return "", callErr(400, "No key to trust.")
	}
	info, err := tunnel.ProbeInfo(b.Gateway(), f.ConnectTimeout, f.dialerFor(b.Address))
	if err != nil {
		return "", callErr(409, "%s doesn't answer now: try again.", displayName(b))
	}
	if !tunnel.SamePin(info.Pin, pin) {
		f.logf("%s's key isn't the one reviewed on the launcher's page any more", b.Tag)
		return "", callErr(409, "%s doesn't show the key you reviewed any more: review it again.", displayName(b))
	}
	switch state, _ := f.pinState(b, pin); state {
	case "changed":
		return "", callErr(403, "You trusted another key for %s before: it can't be replaced here (see the troubleshooting "+
			"guide, The server's key has changed).", displayName(b))
	case "ok":
		return pin.Fingerprint(), nil
	}
	if _, err := TrustGateway(b.Address, pin, TrustOptions{Store: TrustedGateway(f.Layout, b.Address), Accept: true}); err != nil {
		return "", fmt.Errorf("The key couldn't be stored: %v", err)
	}
	f.keyMu.Lock()
	delete(f.shown, strings.ToLower(b.Address))
	f.keyMu.Unlock()
	f.logf("trusting %s's tunnel key %s from now on (reviewed on the launcher's page; %s)", b.Address, pin.Fingerprint(),
		TrustedGateway(f.Layout, b.Address))
	return pin.Fingerprint(), nil
}

// launcherPlay is Play's hand-over to the front: a login without a tag goes to the server tag, and the copy's custom
// skins and maps are what the login's session hello names. An earlier game's session is ended first, also one to the
// same server (LAUNCH2b: a kept session's hello named the copy as the last Play left it, so the
// server refused the player a map Play had just downloaded); the next login opens a new one. The copy's maps and skins
// are set before the session ends, so no login between the two opens a session with the old ones (LAUNCH2b: the copy is the front's, so the create dialog's list is written for the server too). The login
// screen's list is not written (noList: launcher mode installs no picker), and the login delivers nothing (RunClient's
// launcher front has no MapDownload or SkinDownload: Play downloaded what was switched on).
func (f *Front) launcherPlay(tag, copy string) error {
	if _, ok := f.launcherFind(tag); !ok {
		return errors.New("the server isn't in the list any more")
	}
	f.setDefault(tag)
	skins := tunnel.ReadInstalledSkins(copy)
	f.listMu.Lock()
	f.listCopy, f.listSkins, f.noList = copy, skins, true
	f.listMu.Unlock()
	f.switchMu.Lock()
	f.mu.Lock()
	s := f.cur
	f.cur = nil
	f.mu.Unlock()
	f.switchMu.Unlock()
	if s != nil {
		f.logf("session to %s (%s) closed: Play goes to %s with the copy as it is now (a new session hello)", s.b.Tag,
			s.b.Gateway(), tag)
		s.c.Close()
		s.cancelAwayConnects()
	}
	return nil
}
