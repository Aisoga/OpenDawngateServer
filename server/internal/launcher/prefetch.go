package launcher

import (
	"fmt"
	"io"
	"net"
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
	Out       io.Writer     // Start-Client's window
	Log       *logging.Log  // the front's log (nil: none)
	Version   string        // this Start-Client's version ("": version.String())
	Probe     time.Duration // 0: PrefetchProbeTimeout
	Dial      time.Duration // 0: PrefetchDialTimeout
	Limit     time.Duration // 0: PrefetchLimit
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
	if c.Map == nil && c.Skin == nil {
		return false
	}
	b, ok := prefetchServer(c.Bookmarks, c.Preselect)
	if !ok {
		return false
	}
	if c.Version == "" {
		c.Version = version.String()
	}
	if c.Probe == 0 {
		c.Probe = PrefetchProbeTimeout
	}
	if c.Dial == 0 {
		c.Dial = PrefetchDialTimeout
	}
	if c.Limit == 0 {
		c.Limit = PrefetchLimit
	}
	what := "skins and maps"
	switch {
	case c.Map == nil:
		what = "skins"
	case c.Skin == nil:
		what = "maps"
	}
	say := func(format string, a ...any) {
		fmt.Fprintf(c.Out, "  fetch    %s\n", cleanLine(fmt.Sprintf(format, a...)))
	}
	f := &Front{Log: c.Log, Layout: c.Layout, Bookmarks: c.Bookmarks, TunnelIP: c.TunnelIP, Ports: DefaultFrontPorts,
		Version: c.Version, Maps: c.Maps, logWho: "fetch"}
	if f.TunnelIP == nil {
		f.TunnelIP = net.ParseIP(DefaultTunnelAddress)
	}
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
	info, err := tunnel.ProbeInfo(gw, c.Probe, f.dialerFor(b.Address))
	switch {
	case err != nil:
		return skip("%s: no answer from %s within %s (%v)", b.Tag, gw, c.Probe, err)
	case !tunnel.SamePin(known, info.Pin):
		return skip("%s presents another tunnel key (%s) than the one trusted (%s)", gw, info.Pin.Fingerprint(),
			known.Fingerprint())
	case info.Version == "":
		return skip("%s doesn't tell its version (%v)", gw, info.VersionErr)
	case !version.Same(c.Version, info.Version):
		return skip("%s runs version %s, this Start-Client is %s", gw, info.Version, c.Version)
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
	cl := &tunnel.Client{Log: c.Log, Gateway: gw, Pin: info.Pin, TunnelIP: f.TunnelIP, External: true, DialTimeout: c.Dial,
		Release: c.Version, Maps: f.installedMaps(), Skins: f.installedSkins(),
		Deliver: func(int, *net.UDPAddr, []byte) {}} // no game runs yet: nothing comes for it
	if err := cl.Start(); err != nil {
		return skip("%s: the tunnel to %s didn't start (%v)", b.Tag, gw, err)
	}
	s := &frontSession{b: b, c: cl, facts: info.Facts}
	f.deliverMaps(s)
	f.deliverSkins(s)
	done := make(chan struct{})
	go func() {
		f.WaitMapDelivery()
		f.WaitSkinDelivery()
		close(done)
	}()
	timer := time.NewTimer(c.Limit)
	defer timer.Stop()
	select {
	case <-done:
		cl.Close()
	case <-timer.C:
		cl.Close() // the running downloads end with the session
		<-done
		skip("%s: its %s took longer than %s", b.Tag, what, c.Limit)
	}
	f.mapDL.mu.Lock()
	changed = f.mapDL.changed
	f.mapDL.mu.Unlock()
	f.skinDL.mu.Lock()
	changed = changed || f.skinDL.changed
	f.skinDL.mu.Unlock()
	if !changed {
		f.logf("%s (%s): the game holds its %s already", b.Tag, gw, what)
	}
	return changed
}
