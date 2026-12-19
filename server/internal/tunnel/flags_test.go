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

// TestSessionHelloFlags pins the version 6 session hello: version 5's bytes, then the flags byte (bit 0: skin
// downloads off). A version 5 hello is unchanged and reads with no flags; unknown bits are dropped; a cut flags byte
// is an error; a version 4 hello says no flags even when given some.
func TestSessionHelloFlags(t *testing.T) {
	var v [32]byte
	for i := range v {
		v[i] = byte(0xA0 + i%16)
	}
	k := InstalledSkin{Name: "kindra_kit", Version: v}
	v5 := "4447544e" + "0501" + "7f000001" + "0000000000000000" + "00000000000000000000000000000000" + "027631" + "ff" +
		"0000" + "01" + "0a" + hex.EncodeToString([]byte("kindra_kit")) + hex.EncodeToString(v[:])
	h := sessionHello{ver: flagsVersion, tunnelIP: [4]byte{127, 0, 0, 1}, release: "v1", skins: []InstalledSkin{k},
		flags: flagSkinDownloadsOff}
	want := "4447544e" + "0601" + v5[12:] + "01"
	if got := hex.EncodeToString(h.encode()); got != want {
		t.Errorf("encode = %s\nwant     %s", got, want)
	}
	// version 5 stays byte for byte what it was (flags are not written)
	h5 := h
	h5.ver = skinsVersion
	if got := hex.EncodeToString(h5.encode()); got != v5 {
		t.Errorf("version 5 = %s\nwant        %s", got, v5)
	}
	// with maps and a ticket the flags come after the skins; no skins named: 0xFF, then the flags
	withMaps := sessionHello{ver: flagsVersion, release: "v1", maps: []InstalledMap{{Archive: "zz_A.snap"}}, ticket: []byte("tk"),
		skins: []InstalledSkin{k}, flags: flagSkinDownloadsOff}
	if b := withMaps.encode(); !bytes.HasSuffix(b, append(append([]byte("tk\x01\x0akindra_kit"), v[:]...), 1)) {
		t.Errorf("maps and a ticket: %x", b)
	}
	if b := (sessionHello{ver: flagsVersion, flags: flagSkinDownloadsOff}).encode(); !bytes.HasSuffix(b, []byte{skinsNotNamed, 1}) {
		t.Errorf("no skins named: %x", b)
	}
	for _, x := range []sessionHello{h, withMaps, {ver: flagsVersion, release: "v1"}, {ver: flagsVersion, release: "v1",
		skins: []InstalledSkin{}, flags: flagSkinDownloadsOff}, h5} {
		r := bytes.NewReader(x.encode())
		ver, kind, err := readHello(r)
		if err != nil || ver != x.ver || kind != kindSession {
			t.Fatalf("readHello = %d, %d, %v", ver, kind, err)
		}
		back, err := readSessionHello(r, ver)
		wantBack := x
		if x.ver < flagsVersion {
			wantBack.flags = 0 // a version 5 hello says no flags
		}
		if err != nil || !reflect.DeepEqual(back, wantBack) || r.Len() != 0 {
			t.Errorf("readSessionHello(%d) = %+v, %v; want %+v", x.ver, back, err, wantBack)
		}
	}
	// unknown bits are dropped, a missing flags byte is an error
	odd := h.encode()
	odd[len(odd)-1] = 0xFC // bits 2-7 (bit 1 is flagContentChosen since LAUNCH2a: TestSessionHelloContentChosen)
	r := bytes.NewReader(odd)
	ver, _, _ := readHello(r)
	if back, err := readSessionHello(r, ver); err != nil || back.flags != 0 {
		t.Errorf("unknown bits: %+v, %v", back, err)
	}
	cut := h.encode()
	r = bytes.NewReader(cut[:len(cut)-1])
	ver, _, _ = readHello(r)
	if _, err := readSessionHello(r, ver); err == nil {
		t.Error("a hello without its flags byte was read")
	}
	// version 4 writes neither skins nor flags
	r = bytes.NewReader(sessionHello{ver: awayHelloVersion, release: "v1", skins: []InstalledSkin{k}, flags: 1}.encode())
	ver, _, _ = readHello(r)
	if back, err := readSessionHello(r, ver); err != nil || back.flags != 0 || back.skins != nil || r.Len() != 0 {
		t.Errorf("version 4: %+v, %v", back, err)
	}
	// a version 8 hello is answered StatusVersion (a later release; 7 is the mods' since MOD6)
	if _, _, err := readHello(bytes.NewReader([]byte("DGTN\x08\x01"))); err != errVersion {
		t.Errorf("version 8: %v", err)
	}
}

// TestTunnelSkinDownloadsOff: a client with SkinDownloadsOff says version 6 and Addr.SkinDownloadsOff is true (taken
// up again: the new hello's); one without says version 5 as before (false); a gateway of a release before the flags
// (version 5) answers 6 StatusVersion and the client says 5 again, its skins still named and the flag unsaid; one
// before the skin guard (version 4) takes it down to 4.
func TestTunnelSkinDownloadsOff(t *testing.T) {
	buf := &syncBuf{}
	g, _ := startGatewayWith(t, buf, func(g *Gateway) { g.Version = "rel-A" })
	ember := InstalledSkin{Name: "kindra_kit", Version: sha256.Sum256([]byte("ember"))}
	newClient := func(gw *Gateway, log *syncBuf, off bool) *Client {
		c := &Client{Gateway: gw.Addr(), Pin: gw.Identity.Pin, TunnelIP: net.ParseIP(tunIP), DialIP: net.ParseIP(peerIP),
			External: true, Release: "rel-A", Maps: []InstalledMap{}, Skins: []InstalledSkin{ember}, SkinDownloadsOff: off,
			OnAway: func(int, Away) {}}
		if log != nil {
			c.Log = logging.New(log)
		}
		return c
	}
	cbuf := &syncBuf{}
	c := newClient(g, cbuf, true)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	s := c.session(time.Second)
	a := gatewayAddr(g, s.id)
	if !a.SkinDownloadsOff() || !a.TakesAway() {
		t.Errorf("version 6: SkinDownloadsOff %v, TakesAway %v", a.SkinDownloadsOff(), a.TakesAway())
	}
	if skins, named := a.Skins(); !named || !reflect.DeepEqual(skins, []InstalledSkin{ember}) {
		t.Errorf("version 6: Skins() = %+v, %v", skins, named)
	}
	c.Close()
	// taken up again by a version 5 hello: the flag is the new hello's (none)
	if st := rawHello(t, g, sessionHello{ver: skinsVersion, tunnelIP: [4]byte{127, 0, 0, 1}, resumeID: s.id, resumeToken: s.token,
		release: "rel-A", skins: []InstalledSkin{ember}}.encode()); st != StatusOK {
		t.Fatalf("taken up again: %s", StatusText(st))
	}
	if gatewayAddr(g, s.id).SkinDownloadsOff() {
		t.Error("taken up again by version 5: still off")
	}
	// downloads on: version 5, as before
	on := newClient(g, nil, false)
	if err := on.Start(); err != nil {
		t.Fatal(err)
	}
	if gatewayAddr(g, on.session(time.Second).id).SkinDownloadsOff() {
		t.Error("downloads on: the flag is set")
	}
	if on.firstHello() != skinsVersion {
		t.Errorf("downloads on: first hello %d", on.firstHello())
	}
	on.Close()
	if !buf.waitFor(3*time.Second, "skins kindra_kit "+ember.Short()+"; skin downloads off") ||
		!cbuf.waitFor(3*time.Second, "its skins named: kindra_kit "+ember.Short()+" (skin downloads off, said in the hello)") {
		t.Errorf("the logs:\ngateway %s\nclient %s", buf.String(), cbuf.String())
	}
	if (&Addr{}).SkinDownloadsOff() || FakeSessionSkinsAddr(net.ParseIP(tunIP), 1, "x", true, nil).SkinDownloadsOff() ||
		!FakeSessionContentAddr(net.ParseIP(tunIP), 1, "x", true, nil, []InstalledSkin{}, true).SkinDownloadsOff() ||
		FakeSessionContentAddr(net.ParseIP(tunIP), 1, "x", true, nil, []InstalledSkin{}, false).SkinDownloadsOff() {
		t.Error("the fake addresses")
	}

	// a gateway of a release before the flags: version 5 again, the skins named, the flag unsaid
	for _, old := range []struct {
		max   byte
		named bool
		line  string
	}{
		{skinsVersion, true, "takes no flags (a release before them; skin downloads off unsaid): session hello version 5"},
		{awayHelloVersion, false, "takes no skin list (a release before it): session hello version 4"},
	} {
		gbuf, obuf := &syncBuf{}, &syncBuf{}
		og, _ := startGatewayWith(t, gbuf, func(g *Gateway) { g.Version = "rel-A"; g.maxSessionHello = old.max })
		oc := newClient(og, obuf, true)
		if err := oc.Start(); err != nil {
			t.Fatalf("a gateway of version %d: %v", old.max, err)
		}
		oa := gatewayAddr(og, oc.session(time.Second).id)
		if _, named := oa.Skins(); named != old.named || oa.SkinDownloadsOff() || !oa.TakesAway() {
			t.Errorf("a gateway of version %d: skins named %v, off %v, takes away %v", old.max, named, oa.SkinDownloadsOff(),
				oa.TakesAway())
		}
		if !obuf.waitFor(3*time.Second, old.line) || !gbuf.waitFor(3*time.Second, "tunnel version 6 not supported") ||
			strings.Contains(gbuf.String(), "skin downloads off") {
			t.Errorf("a gateway of version %d, the logs:\nclient %s\ngateway %s", old.max, obuf.String(), gbuf.String())
		}
		oc.Close()
	}
}
