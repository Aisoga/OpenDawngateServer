package launcher

import (
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/moviepatch"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/version"
)

// The start's fetch's bounds (prefetch): the probe, the session's connect and the whole fetch.
const (
	PrefetchProbeTimeout = 2 * time.Second
	PrefetchDialTimeout  = 5 * time.Second
	PrefetchLimit        = 90 * time.Second
)

// prefetchConfig is what the start's fetch needs: the player's list and its trusted keys, the player copy (set up
// already), the maps folder's entries and both deliveries (nil: that half is off).
type prefetchConfig struct {
	Layout    setup.Layout
	Bookmarks *Bookmarks
	// Preselect is the server the login screen preselects when Start-Client was told one (a tag; ""), else the list's
	// last used one is asked.
	Preselect string
	TunnelIP  net.IP           // the loopback address a gateway on this PC is dialled from (tests, lanes)
	Maps      []moviepatch.Map // the maps folder's create-dialog entries (folderDialogMaps)
	Map       *MapDownload
	Skin      *SkinDownload
	Mod       *ModDownload  // MOD6: mod delivery (moddist.go; nil: none)
	Out       io.Writer     // Start-Client's window
	Log       *logging.Log  // the front's log (nil: none)
	Version   string        // this Start-Client's version ("": version.String())
	Probe     time.Duration // 0: PrefetchProbeTimeout
	Dial      time.Duration // 0: PrefetchDialTimeout
	Limit     time.Duration // 0: PrefetchLimit
}

// defaults fills in this Start-Client's version and the probe's and connect's bounds (the limit stays the caller's).
func (c prefetchConfig) defaults() prefetchConfig {
	if c.Version == "" {
		c.Version = version.String()
	}
	if c.Probe == 0 {
		c.Probe = PrefetchProbeTimeout
	}
	if c.Dial == 0 {
		c.Dial = PrefetchDialTimeout
	}
	return c
}

// prefetchServer is the server the start's fetch asks: the preselected one, else the list's last used one (a server a
// login went to). false when there is none, or it is This PC (its skins and maps are this folder's own).
func prefetchServer(bm *Bookmarks, preselect string) (Bookmark, bool) {
	if bm == nil {
		return Bookmark{}, false
	}
	var b Bookmark
	var ok bool
	if preselect != "" {
		b, ok = bm.Find(preselect)
	} else if b, ok = bm.Last(); ok && b.LastUsed == "" {
		ok = false // no login went to any server yet
	}
	if !ok || b.Tag == ThisPCTag {
		return Bookmark{}, false
	}
	return b, true
}

// prefetch is Start-Client's fetch at its start (PREFETCH), after the player copy is set up and before the game starts:
// it asks the server the login screen preselects (prefetchServer) for its skins and maps, through a tunnel session
// of its own, with the login's own delivery (deliverMaps, deliverSkins: the same checks, the same folders), and waits
// for both, at most Limit. changed says whether a package is now in the skins or maps folder that the copy doesn't
// hold yet: the caller sets the copy up again, so the game starts with it. Nothing is asked when both deliveries are
// off, of a server whose key isn't trusted yet (the login confirms it), of one presenting another key or of another
// release; every skip, failure or the time limit is one line, and the login's delivery tries again.
func prefetch(c prefetchConfig) (changed bool) {
	if c.Map == nil && c.Skin == nil && c.Mod == nil {
		return false
	}
	b, ok := prefetchServer(c.Bookmarks, c.Preselect)
	if !ok {
		return false
	}
	c = c.defaults()
	if c.Limit == 0 {
		c.Limit = PrefetchLimit
	}
	what := contentWords(c)
	say := func(format string, a ...any) {
		fmt.Fprintf(c.Out, "  fetch    %s\n", cleanLine(fmt.Sprintf(format, a...)))
	}
	f := newFetchFront(c)
	skip := func(format string, a ...any) bool {
		why := fmt.Sprintf(format, a...)
		f.logf("%s; the game starts now", why)
		say("%s; the game starts now, tried again at the login", why)
		return false
	}
	gw := b.Gateway()
	known, trusted := f.trustedPin(b)
	if !trusted {
		f.logf("%s (%s): its tunnel key isn't trusted yet: its %s come at the login, after the key is confirmed", b.Tag, gw, what)
		return false // a first visit: the login confirms the key, and its delivery brings them
	}
	say("asking %s (%s) for its %s before the game starts", b.Tag, gw, what)
	fc, err := openFetch(c, f, b, known)
	if err != nil {
		return skip("%v", err)
	}
	changed, cut := fc.deliver(c.Limit, nil)
	if cut {
		skip("%s: its %s took longer than %s", b.Tag, what, c.Limit)
	}
	if !changed {
		f.logf("%s (%s): the game holds its %s already", b.Tag, gw, what)
	}
	return changed
}

// newFetchFront is the fetch's own front: the player's list and keys, the copy's folder maps, its log lines "fetch".
func newFetchFront(c prefetchConfig) *Front {
	f := &Front{Log: c.Log, Layout: c.Layout, Bookmarks: c.Bookmarks, TunnelIP: c.TunnelIP, Ports: DefaultFrontPorts,
		Version: c.Version, Maps: c.Maps, logWho: "fetch"}
	if f.TunnelIP == nil {
		f.TunnelIP = net.ParseIP(DefaultTunnelAddress)
	}
	return f
}

// fetchConn is a fetch's own tunnel session to a server (no game runs on it): the start's fetch's, and the launcher's
// for a server's content list and Play's downloads (launchercontent.go).
type fetchConn struct {
	f *Front
	s *frontSession
}

// Close ends the session (a running download ends with it).
func (fc *fetchConn) Close() { fc.s.c.Close() }

// openFetch probes b (the key it presents against known, the trusted one; its version against c.Version) and opens the
// fetch's session to it, with c's deliveries (BeforeStart) on f. The error is the line that says why not.
func openFetch(c prefetchConfig, f *Front, b Bookmark, known tunnel.Pin) (*fetchConn, error) {
	gw := b.Gateway()
	info, err := tunnel.ProbeInfo(gw, c.Probe, f.dialerFor(b.Address))
	switch {
	case err != nil:
		return nil, fmt.Errorf("%s: no answer from %s within %s (%v)", b.Tag, gw, c.Probe, err)
	case !tunnel.SamePin(known, info.Pin):
		return nil, fmt.Errorf("%s presents another tunnel key (%s) than the one trusted (%s)", gw, info.Pin.Fingerprint(),
			known.Fingerprint())
	case info.Version == "":
		return nil, fmt.Errorf("%s doesn't tell its version (%v)", gw, info.VersionErr)
	case !version.Same(c.Version, info.Version):
		return nil, fmt.Errorf("%s runs version %s, this Start-Client is %s", gw, info.Version, c.Version)
	}
	copy := c.Layout.ClientCopy()
	f.listCopy = copy
	f.listSkins = tunnel.ReadInstalledSkins(copy)
	if c.Map != nil {
		m := *c.Map
		m.BeforeStart = true
		f.MapDownload = &m
	}
	if c.Skin != nil {
		s := *c.Skin
		s.BeforeStart = true
		f.SkinDownload = &s
	}
	if c.Mod != nil {
		m := *c.Mod
		m.BeforeStart = true
		f.ModDownload = &m
	}
	cl := &tunnel.Client{Log: c.Log, Gateway: gw, Pin: info.Pin, TunnelIP: f.TunnelIP, External: true, DialTimeout: c.Dial,
		Release: c.Version, Maps: f.installedMaps(), Skins: f.installedSkins(), Mods: InstalledMods(copy),
		RankGate: setup.CopyHasRankGate(copy),
		Deliver:  func(int, *net.UDPAddr, []byte) {}} // no game runs yet: nothing comes for it
	if err := cl.Start(); err != nil {
		return nil, fmt.Errorf("%s: the tunnel to %s didn't start (%v)", b.Tag, gw, err)
	}
	return &fetchConn{f: f, s: &frontSession{b: b, c: cl, facts: info.Facts}}, nil
}

// deliver runs both deliveries on the session and waits for them, at most limit (0: no limit) and until stop is
// closed (nil: never); then it closes the session. changed says whether a package is now in a folder that the copy
// doesn't hold yet (the setup has something to install), cut whether the limit or stop ended the wait.
func (fc *fetchConn) deliver(limit time.Duration, stop <-chan struct{}) (changed, cut bool) {
	f := fc.f
	f.deliverMaps(fc.s)
	f.deliverSkins(fc.s)
	f.deliverMods(fc.s)
	done := make(chan struct{})
	go func() {
		f.WaitMapDelivery()
		f.WaitSkinDelivery()
		f.WaitModDelivery()
		close(done)
	}()
	var timeout <-chan time.Time
	if limit > 0 {
		timer := time.NewTimer(limit)
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case <-done:
	case <-timeout:
		cut = true
	case <-stop:
		cut = true
	}
	fc.Close() // the running downloads end with the session
	<-done
	f.mapDL.mu.Lock()
	changed = f.mapDL.changed
	f.mapDL.mu.Unlock()
	f.skinDL.mu.Lock()
	changed = changed || f.skinDL.changed
	f.skinDL.mu.Unlock()
	f.modDL.mu.Lock()
	changed = changed || f.modDL.changed
	f.modDL.mu.Unlock()
	return changed, cut
}

// contentWords names what the start's fetch asks for ("skins, maps and mods", "skins", ...).
func contentWords(c prefetchConfig) string {
	var w []string
	if c.Skin != nil {
		w = append(w, "skins")
	}
	if c.Map != nil {
		w = append(w, "maps")
	}
	if c.Mod != nil {
		w = append(w, "mods")
	}
	switch len(w) {
	case 0:
		return "content"
	case 1:
		return w[0]
	}
	return strings.Join(w[:len(w)-1], ", ") + " and " + w[len(w)-1]
}
