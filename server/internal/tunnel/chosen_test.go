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

// TestSessionHelloContentChosen pins the version 6 hello's bit 1 (flagContentChosen, LAUNCH2a): the bytes of a hello
// with the bit alone (0x02) and with both bits (0x03), each read back whole; a reader keeps both known bits and drops
// the others.
func TestSessionHelloContentChosen(t *testing.T) {
	var v [32]byte
	for i := range v {
		v[i] = byte(0xA0 + i%16)
	}
	k := InstalledSkin{Name: "kindra_kit", Version: v}
	// version 5's bytes of TestSessionHelloFlags with version 6, then the flags byte
	head := "4447544e" + "0601" + "7f000001" + "0000000000000000" + "00000000000000000000000000000000" + "027631" + "ff" +
		"0000" + "01" + "0a" + hex.EncodeToString([]byte("kindra_kit")) + hex.EncodeToString(v[:])
	for _, c := range []struct {
		flags byte
		tail  string
	}{{flagContentChosen, "02"}, {flagContentChosen | flagSkinDownloadsOff, "03"}} {
		h := sessionHello{ver: flagsVersion, tunnelIP: [4]byte{127, 0, 0, 1}, release: "v1", skins: []InstalledSkin{k},
			flags: c.flags}
		if got := hex.EncodeToString(h.encode()); got != head+c.tail {
			t.Errorf("flags %#x: encode = %s\nwant              %s", c.flags, got, head+c.tail)
		}
		r := bytes.NewReader(h.encode())
		ver, _, err := readHello(r)
		if err != nil {
			t.Fatal(err)
		}
		back, err := readSessionHello(r, ver)
		if err != nil || !reflect.DeepEqual(back, h) || r.Len() != 0 {
			t.Errorf("flags %#x: read %+v, %v", c.flags, back, err)
		}
	}
	odd := (sessionHello{ver: flagsVersion, release: "v1", flags: 0xFF}).encode()
	r := bytes.NewReader(odd)
	ver, _, _ := readHello(r)
	if back, err := readSessionHello(r, ver); err != nil || back.flags != knownFlags || knownFlags != 0x03 {
		t.Errorf("0xFF: %+v, %v (known %#x)", back, err, knownFlags)
	}
	if got := flagWords(knownFlags); got != "skin downloads off and content chosen in the launcher" {
		t.Errorf("flagWords = %q", got)
	}
}

// TestTunnelContentChosen: a client with ContentChosen says version 6 and Addr.ContentChosen is true (and
// SkinDownloadsOff false); the gateway's and the client's lines say so; a client without it says version 5 as before
// (false); a gateway of a release before the flags takes the client down to version 5, the bit unsaid.
func TestTunnelContentChosen(t *testing.T) {
	buf := &syncBuf{}
	g, _ := startGatewayWith(t, buf, func(g *Gateway) { g.Version = "rel-A" })
	ember := InstalledSkin{Name: "kindra_kit", Version: sha256.Sum256([]byte("ember"))}
	newClient := func(gw *Gateway, log *syncBuf, chosen bool) *Client {
		c := &Client{Gateway: gw.Addr(), Pin: gw.Identity.Pin, TunnelIP: net.ParseIP(tunIP), DialIP: net.ParseIP(peerIP),
			External: true, Release: "rel-A", Maps: []InstalledMap{}, Skins: []InstalledSkin{ember}, ContentChosen: chosen,
			OnAway: func(int, Away) {}}
		if log != nil {
			c.Log = logging.New(log)
		}
		return c
	}
	cbuf := &syncBuf{}
	c := newClient(g, cbuf, true)
	if c.firstHello() != flagsVersion {
		t.Errorf("chosen: first hello %d", c.firstHello())
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	a := gatewayAddr(g, c.session(time.Second).id)
	if !a.ContentChosen() || a.SkinDownloadsOff() || !a.TakesAway() {
		t.Errorf("chosen: ContentChosen %v, SkinDownloadsOff %v, TakesAway %v", a.ContentChosen(), a.SkinDownloadsOff(),
			a.TakesAway())
	}
	c.Close()
	if !buf.waitFor(3*time.Second, "skins kindra_kit "+ember.Short()+"; content chosen in the launcher") ||
		!cbuf.waitFor(3*time.Second, "(content chosen in the launcher, said in the hello)") {
		t.Errorf("the logs:\ngateway %s\nclient %s", buf.String(), cbuf.String())
	}
	plain := newClient(g, nil, false)
	if err := plain.Start(); err != nil {
		t.Fatal(err)
	}
	if gatewayAddr(g, plain.session(time.Second).id).ContentChosen() || plain.firstHello() != skinsVersion {
		t.Errorf("without the launcher: chosen, or first hello %d", plain.firstHello())
	}
	plain.Close()
	if (&Addr{}).ContentChosen() || FakeSessionContentAddr(net.ParseIP(tunIP), 1, "x", true, nil, nil, true).ContentChosen() ||
		!FakeSessionChosenAddr(net.ParseIP(tunIP), 1, "x", true, nil, []InstalledSkin{}).ContentChosen() {
		t.Error("the fake addresses")
	}

	gbuf, obuf := &syncBuf{}, &syncBuf{}
	og, _ := startGatewayWith(t, gbuf, func(g *Gateway) { g.Version = "rel-A"; g.maxSessionHello = skinsVersion })
	oc := newClient(og, obuf, true)
	if err := oc.Start(); err != nil {
		t.Fatal(err)
	}
	if oa := gatewayAddr(og, oc.session(time.Second).id); oa.ContentChosen() {
		t.Error("a gateway of version 5: chosen")
	}
	if !obuf.waitFor(3*time.Second, "takes no flags (a release before them; content chosen in the launcher unsaid)") ||
		strings.Contains(gbuf.String(), "content chosen") {
		t.Errorf("a gateway of version 5, the logs:\nclient %s\ngateway %s", obuf.String(), gbuf.String())
	}
	oc.Close()
}
