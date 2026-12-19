package tunnel

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/logging"
)

// TestSessionHelloMods pins the version 7 session hello (MOD6, R5): version 6's bytes (the flags byte always written),
// then the mods: a count and per mod its id's length, its id and its version. Rankgate's flag bit is kept only in
// version 7 (written and read); an empty list reads back as named and empty; the strict reader refuses more than
// MaxHelloMods, a bad id and an id twice; a version 6 hello reads with no mods (not named).
func TestSessionHelloMods(t *testing.T) {
	var v [32]byte
	for i := range v {
		v[i] = byte(0xB0 + i%16)
	}
	m := InstalledMod{ID: "tm_rules", Version: v}
	h := sessionHello{ver: modsVersion, tunnelIP: [4]byte{127, 0, 0, 1}, release: "v1", skins: []InstalledSkin{},
		flags: flagRankGate, mods: []InstalledMod{m}}
	want := "4447544e" + "0701" + "7f000001" + "0000000000000000" + "00000000000000000000000000000000" + "027631" + "ff" +
		"0000" + "00" + "04" + "01" + "08" + hex.EncodeToString([]byte("tm_rules")) + hex.EncodeToString(v[:])
	if got := hex.EncodeToString(h.encode()); got != want {
		t.Errorf("encode = %s\nwant     %s", got, want)
	}
	for _, x := range []sessionHello{h, {ver: modsVersion, release: "v1", skins: []InstalledSkin{}, mods: []InstalledMod{}},
		{ver: modsVersion, release: "v1", maps: []InstalledMap{{Archive: "zz_A.snap"}}, ticket: []byte("tk"),
			skins: []InstalledSkin{{Name: "kindra_kit"}}, flags: flagContentChosen | flagRankGate, mods: []InstalledMod{m}}} {
		r := bytes.NewReader(x.encode())
		ver, _, err := readHello(r)
		if err != nil || ver != modsVersion {
			t.Fatalf("readHello = %d, %v", ver, err)
		}
		back, err := readSessionHello(r, ver)
		if err != nil || !reflect.DeepEqual(back, x) || r.Len() != 0 {
			t.Errorf("readSessionHello = %+v, %v; want %+v", back, err, x)
		}
	}
	// version 6: no mods, and rankgate's bit neither written nor read
	h6 := h
	h6.ver = flagsVersion
	b6 := h6.encode()
	if b6[len(b6)-1] != 0 {
		t.Errorf("version 6 wrote the flags %x", b6[len(b6)-1])
	}
	b6[len(b6)-1] = flagRankGate
	r := bytes.NewReader(b6)
	ver, _, _ := readHello(r)
	if back, err := readSessionHello(r, ver); err != nil || back.mods != nil || back.flags != 0 {
		t.Errorf("version 6: %+v, %v", back, err)
	}
	// the strict reader
	bad := func(what string, ms []InstalledMod, count int) {
		b := (sessionHello{ver: modsVersion, release: "v1", mods: ms}).encode()
		if count >= 0 {
			cut := len(b) - len(appendMods(nil, ms))
			b = append(b[:cut:cut], byte(count))
			for _, x := range ms {
				b = append(append(append(b, byte(len(x.ID))), x.ID...), x.Version[:]...)
			}
		}
		r := bytes.NewReader(b)
		ver, _, _ := readHello(r)
		if _, err := readSessionHello(r, ver); err == nil {
			t.Errorf("%s: read", what)
		}
	}
	many := make([]InstalledMod, MaxHelloMods+1)
	for i := range many {
		many[i] = InstalledMod{ID: "tm_" + string(rune('a'+i))}
	}
	bad("too many", many, len(many))
	bad("a bad id", []InstalledMod{{ID: "../x"}}, -1)
	bad("twice", []InstalledMod{m, m}, -1)
	b := h.encode()
	r = bytes.NewReader(b[:len(b)-5])
	ver, _, _ = readHello(r)
	if _, err := readSessionHello(r, ver); err == nil {
		t.Error("a cut mod list was read")
	}
	if got := ModsOf([]string{"tm_rules", "bad id", "tm_ranks", "tm_rules"}, map[string]string{"tm_rules": m.Hex(),
		"tm_ranks": "zz", "bad id": m.Hex()}); len(got) != 1 || got[0] != m {
		t.Errorf("ModsOf = %+v", got)
	}
	if got := ModsOf(nil, nil); got == nil || len(got) != 0 {
		t.Errorf("ModsOf of none = %#v", got)
	}
}

// TestTunnelMods (R5): a client with OnAway and Mods says version 7, and the gateway's Addr.Mods names them with
// rankgate and named true; an empty list is named and empty; a client without Mods says version 5 (not named); a
// gateway of a release before mod delivery answers 7 StatusVersion and the client steps down to 6 (a flag to say) or
// 5, the mods unsaid (not named there).
func TestTunnelMods(t *testing.T) {
	buf := &syncBuf{}
	g, _ := startGatewayWith(t, buf, func(g *Gateway) { g.Version = "rel-A" })
	m := InstalledMod{ID: "tm_rules", Version: sha256.Sum256([]byte("tm_rules"))}
	newClient := func(gw *Gateway, log *syncBuf, mods []InstalledMod, rg, off bool) *Client {
		c := &Client{Gateway: gw.Addr(), Pin: gw.Identity.Pin, TunnelIP: net.ParseIP(tunIP), DialIP: net.ParseIP(peerIP),
			External: true, Release: "rel-A", Maps: []InstalledMap{}, Skins: []InstalledSkin{}, Mods: mods, RankGate: rg,
			SkinDownloadsOff: off, OnAway: func(int, Away) {}}
		if log != nil {
			c.Log = logging.New(log)
		}
		return c
	}
	cbuf := &syncBuf{}
	c := newClient(g, cbuf, []InstalledMod{m}, true, false)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	a := gatewayAddr(g, c.session(time.Second).id)
	if mods, rg, named := a.Mods(); !named || !rg || !reflect.DeepEqual(mods, map[string]string{"tm_rules": m.Hex()}) {
		t.Errorf("version 7: %v %v %v", mods, rg, named)
	}
	if !a.TakesAway() {
		t.Error("version 7 doesn't take away messages")
	}
	c.Close()
	if !buf.waitFor(3*time.Second, "mods tm_rules "+m.Hex()[:16]+"; rankgate") ||
		!cbuf.waitFor(3*time.Second, "its mods named: tm_rules "+m.Hex()[:16]+"; rankgate") {
		t.Errorf("the logs:\ngateway %s\nclient %s", buf.String(), cbuf.String())
	}
	empty := newClient(g, nil, []InstalledMod{}, true, false)
	if err := empty.Start(); err != nil {
		t.Fatal(err)
	}
	if mods, rg, named := gatewayAddr(g, empty.session(time.Second).id).Mods(); !named || !rg || len(mods) != 0 {
		t.Errorf("an empty list: %v %v %v", mods, rg, named)
	}
	empty.Close()
	old := newClient(g, nil, nil, true, false)
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	if _, rg, named := gatewayAddr(g, old.session(time.Second).id).Mods(); named || rg || old.firstHello() != skinsVersion {
		t.Errorf("no list: named %v, rankgate %v, hello %d", named, rg, old.firstHello())
	}
	old.Close()
	for _, x := range []struct {
		off  bool
		line string
	}{
		{true, "takes no mod list (a release before it): session hello version 6"},
		{false, "takes no mod list (a release before it): session hello version 5"},
	} {
		gbuf, obuf := &syncBuf{}, &syncBuf{}
		og, _ := startGatewayWith(t, gbuf, func(g *Gateway) { g.Version = "rel-A"; g.maxSessionHello = flagsVersion })
		oc := newClient(og, obuf, []InstalledMod{m}, true, x.off)
		if err := oc.Start(); err != nil {
			t.Fatalf("an older gateway: %v", err)
		}
		oa := gatewayAddr(og, oc.session(time.Second).id)
		if _, _, named := oa.Mods(); named || oa.SkinDownloadsOff() != x.off || !oa.TakesAway() {
			t.Errorf("an older gateway: mods named %v, off %v", named, oa.SkinDownloadsOff())
		}
		if !obuf.waitFor(3*time.Second, x.line) || !gbuf.waitFor(3*time.Second, "tunnel version 7 not supported") ||
			strings.Contains(gbuf.String(), "rankgate") {
			t.Errorf("an older gateway, the logs:\nclient %s\ngateway %s", obuf.String(), gbuf.String())
		}
		oc.Close()
	}
	if _, _, named := (&Addr{}).Mods(); named {
		t.Error("an address without a session named mods")
	}
	if mods, rg, named := FakeSessionModsAddr(net.ParseIP(tunIP), 1, "x", true, []InstalledMod{m}, true).Mods(); !named || !rg ||
		mods["tm_rules"] != m.Hex() {
		t.Error("the fake address")
	}
}
